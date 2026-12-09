package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SwastikGorai/PagePlayer/internal/audio"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

const (
	QuotaExceeded   = "quota_exceeded"
	maxArticleChars = 200_000
	synthAttempts   = 3
)

var (
	synthBackoff = 2 * time.Second
	errYield     = errors.New("worker: yielded to a higher-priority job")
)

type permanentError struct {
	reason string
}

func (e *permanentError) Error() string { return e.reason }

func permanent(format string, args ...any) error {
	return &permanentError{fmt.Sprintf(format, args...)}
}

type Config struct {
	MinWords      int
	Lease         time.Duration
	PollInterval  time.Duration
	MaxAttempts   int
	RetryBackoff  time.Duration
	Retention     time.Duration
	SweepInterval time.Duration
	BillingGrace  time.Duration
}

type Worker struct {
	ID        string
	DB        *store.DB
	Queue     *queue.Queue
	Blobs     store.BlobStore
	Pool      *Pool
	Fetcher   *extract.Fetcher
	Extractor extract.Extractor
	Submit    *Submitter
	Cfg       Config
	Log       *slog.Logger
}

type timings struct {
	queueWait, fetch, extract, firstChunk, total time.Duration
	chunks, synthesized                          int
	revisionID                                   string
}

func (w *Worker) Run(ctx context.Context, wake <-chan struct{}) {
	var wg sync.WaitGroup
	freed := make(chan struct{}, 1)
	slots := map[string]chan struct{}{}
	for _, engine := range w.Pool.Engines() {
		slots[engine] = make(chan struct{}, w.Pool.Capacity(engine))
	}
	poll := time.NewTicker(w.Cfg.PollInterval)
	defer poll.Stop()
	sweep := time.NewTicker(w.Cfg.SweepInterval)
	defer sweep.Stop()
	for {
		for engine, sem := range slots {
			for claimed := true; claimed && ctx.Err() == nil; {
				select {
				case sem <- struct{}{}:
				default:
					claimed = false
					continue
				}
				job, err := w.Queue.Claim(ctx, engine, w.ID, w.Cfg.Lease)
				if err != nil {
					<-sem
					claimed = false
					if !errors.Is(err, queue.ErrNoJob) && ctx.Err() == nil {
						w.Log.Error("claim failed", "engine", engine, "error", err)
					}
					continue
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					w.process(ctx, job)
					<-sem
					select {
					case freed <- struct{}{}:
					default:
					}
				}()
			}
		}
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-wake:
		case <-freed:
		case <-poll.C:
		case <-sweep.C:
			if res, err := Sweep(ctx, w.DB, w.Queue, w.Blobs, w.Cfg.Retention); err != nil {
				w.Log.Error("sweep failed", "error", err)
			} else {
				w.Log.Info("sweep", "jobs", res.Jobs, "revisions", res.Revisions, "segments", res.Segments)
			}
			w.prewarmAll(ctx)
		}
	}
}

func (w *Worker) prewarmAll(ctx context.Context) {
	sites, err := w.DB.ListSites(ctx)
	if err != nil {
		w.Log.Error("prewarm", "error", err)
		return
	}
	for _, site := range sites {
		if site.SitemapURL == "" || site.Status != store.SiteActive {
			continue
		}
		res, err := Prewarm(ctx, w.Submit, w.Fetcher, site)
		attrs := []any{"site", site.Slug, "queued", res.Queued, "skipped", res.Skipped, "rejected", res.Rejected,
			"cap_reached", res.CapReached, "estimated_minutes", int(res.Estimate(w.Pool.Capacity(site.Engine)).Minutes())}
		if err != nil {
			attrs = append(attrs, "error", err.Error())
		}
		w.Log.Info("prewarm", attrs...)
	}
}

func (w *Worker) RunOnce(ctx context.Context) bool {
	for _, engine := range w.Pool.Engines() {
		job, err := w.Queue.Claim(ctx, engine, w.ID, w.Cfg.Lease)
		if err == nil {
			w.process(ctx, job)
			return true
		}
	}
	return false
}

func (w *Worker) process(ctx context.Context, job queue.Job) {
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for {
			select {
			case <-jobCtx.Done():
				return
			case <-time.After(w.Cfg.Lease / 3):
				if err := w.Queue.Renew(jobCtx, job.ID, w.ID, w.Cfg.Lease); errors.Is(err, queue.ErrLeaseLost) {
					cancel()
					return
				}
			}
		}
	}()

	start := time.Now()
	t := &timings{queueWait: start.Sub(job.CreatedAt)}
	err := w.run(jobCtx, job, t)
	t.total = time.Since(start)

	done, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	outcome := "done"
	var perm *permanentError
	var finish error
	switch {
	case err == nil:
		finish = w.Queue.Complete(done, job.ID, w.ID)
	case errors.Is(err, errYield):
		outcome = "yielded"
		finish = w.Queue.Requeue(done, job.ID, w.ID)
	case ctx.Err() != nil:
		outcome = "interrupted"
		finish = w.Queue.Requeue(done, job.ID, w.ID)
	case jobCtx.Err() != nil:
		outcome = "lease lost"
	case errors.As(err, &perm) || job.Attempts >= w.Cfg.MaxAttempts:
		outcome = "failed"
		if t.revisionID != "" {
			w.DB.FailRevision(done, job.SiteID, t.revisionID, err.Error())
		}
		finish = w.Queue.Fail(done, job.ID, w.ID, err.Error())
	default:
		outcome = "retrying"
		finish = w.Queue.Retry(done, job.ID, w.ID, err.Error(), time.Duration(job.Attempts)*w.Cfg.RetryBackoff)
	}
	attrs := []any{"job", job.ID, "kind", job.Kind, "outcome", outcome, "attempt", job.Attempts,
		"queue_wait_ms", t.queueWait.Milliseconds(), "fetch_ms", t.fetch.Milliseconds(), "extract_ms", t.extract.Milliseconds(),
		"first_chunk_ms", t.firstChunk.Milliseconds(), "total_ms", t.total.Milliseconds(),
		"chunks", t.chunks, "synthesized", t.synthesized}
	if err != nil {
		attrs = append(attrs, "error", err.Error())
	}
	if finish != nil {
		attrs = append(attrs, "finish_error", finish.Error())
	}
	w.Log.Info("job", attrs...)
}

func (w *Worker) run(ctx context.Context, job queue.Job, t *timings) error {
	site, err := w.DB.SiteByID(ctx, job.SiteID)
	if err != nil {
		return err
	}
	post, err := w.DB.PostByID(ctx, site.ID, job.PostID)
	if err != nil {
		return err
	}
	if site.Status != store.SiteActive {
		return permanent("the site is suspended")
	}
	if len(site.Domains) == 0 {
		return permanent("the site has no verified domain")
	}
	limits, err := w.DB.Limits(ctx, site.ID, w.Cfg.BillingGrace)
	if err != nil {
		return err
	}
	if !limits.AccountActive {
		return permanent("the account is suspended")
	}
	if !limits.Allows(site.Engine) {
		return permanent("%s: the %s engine is not in this account's plan", QuotaExceeded, site.Engine)
	}

	info, voices, err := w.Pool.Describe(site.Engine)
	if err != nil {
		return err
	}
	voice, err := audio.ProfileFor(info, voices, site.Voice, site.Speed)
	if err != nil {
		return permanent("%v", err)
	}
	profile := voice.String()
	currentProfile := ""
	if post.CurrentRevisionID != nil {
		if rev, err := w.DB.RevisionByID(ctx, site.ID, *post.CurrentRevisionID); err == nil {
			currentProfile = rev.VoiceProfile
		} else if !errors.Is(err, store.ErrNoRow) {
			return err
		}
	}
	etag, lastModified := "", ""
	// A conditional GET may skip the work only when the stored revision was rendered
	// with today's voice and no explicit re-check is pending (dirty): a 304 would
	// otherwise silently drop a voice change or a published edit.
	if job.Kind == queue.KindRevalidate && post.CurrentRevisionID != nil && !post.Dirty && currentProfile == profile {
		etag, lastModified = post.ETag, post.LastModified
	}
	began := time.Now()
	page, err := w.Fetcher.Fetch(ctx, post.URL, site.Domains, etag, lastModified)
	t.fetch = time.Since(began)
	if errors.Is(err, extract.ErrBlocked) || errors.Is(err, extract.ErrTooLarge) {
		return w.reject(ctx, post, err.Error())
	}
	if err != nil {
		return err
	}
	if page.NotModified {
		return w.DB.SavePostFetch(ctx, post)
	}

	began = time.Now()
	art, err := w.Extractor.Extract(page, extract.Options{ContentSelector: site.ContentSelector, ExcludeSelectors: site.ExcludeSelectors}, w.Cfg.MinWords)
	t.extract = time.Since(began)
	var notArticle *extract.NotArticleError
	if errors.As(err, &notArticle) {
		return w.reject(ctx, post, err.Error())
	}
	if err != nil {
		return permanent("%v", err)
	}

	canonical := art.Canonical
	if canonical == "" {
		canonical, _ = extract.NormalizeURL(page.URL)
	}
	if canonical != "" && canonical != post.URL {
		return w.redirect(ctx, site, post, job, canonical)
	}

	paragraphs := audio.Normalize(art.Text())
	rev, err := w.DB.FindOrCreateRevision(ctx, site.ID, post.ID, audio.ContentHash(paragraphs), profile)
	if err != nil {
		return err
	}
	t.revisionID = rev.ID
	if err := w.Queue.SetRevision(ctx, job.ID, w.ID, rev.ID); err != nil {
		return err
	}
	post.Title, post.Status, post.RejectReason, post.CanonicalPostID = art.Title, store.PostOK, "", nil
	post.ETag, post.LastModified = page.ETag, page.LastModified
	if !art.Published.IsZero() {
		post.PublishedAt = &art.Published
	}
	if err := w.DB.SavePostFetch(ctx, post); err != nil {
		return err
	}
	if rev.Status == store.RevisionReady {
		if post.CurrentRevisionID != nil && *post.CurrentRevisionID == rev.ID {
			return nil
		}
		return w.DB.Promote(ctx, site.ID, post.ID, rev.ID, rev.AudioKey, rev.AudioBytes, rev.DurationMS)
	}

	chunks := audio.Chunks(paragraphs, info.MaxCharsPerRequest)
	t.chunks = len(chunks)
	chars := 0
	hashes := make([]string, len(chunks))
	for i, c := range chunks {
		hashes[i] = audio.Hash(c)
		chars += utf8.RuneCountInString(c)
	}
	if chars > maxArticleChars {
		return permanent("the article is %d characters long; the limit is %d", chars, maxArticleChars)
	}
	if err := w.DB.SetRevisionChunks(ctx, site.ID, rev.ID, hashes); err != nil {
		return err
	}

	synthChars := 0
	synth := &audio.Synth{
		TTS: w.Pool.Speaker(site.Engine), Blobs: w.Blobs, Voice: voice.Voice, Speed: site.Speed, Profile: profile, Scope: site.ID,
		Lookup: func(ctx context.Context, seg audio.Segment) (audio.Segment, bool, error) {
			row, err := w.DB.GetSegment(ctx, site.ID, profile, seg.Hash)
			if errors.Is(err, store.ErrNoRow) {
				return seg, false, nil
			}
			seg.Key, seg.Bytes = row.BlobKey, row.Bytes
			return seg, err == nil, err
		},
		Record: func(ctx context.Context, seg audio.Segment) error {
			return w.DB.PutSegment(ctx, store.Segment{SiteID: site.ID, VoiceProfile: profile, ChunkHash: seg.Hash, BlobKey: seg.Key, Bytes: seg.Bytes}, synthChars)
		},
	}

	segments := make([]audio.Segment, len(chunks))
	cached := make([]bool, len(chunks))
	needed := int64(0)
	for i, c := range chunks {
		if segments[i], cached[i], err = synth.Cached(ctx, i, c); err != nil {
			return err
		}
		if !cached[i] {
			needed += int64(utf8.RuneCountInString(c))
		}
	}
	if site.QuotaCharsPerDay > 0 && needed > 0 {
		used, err := w.DB.UsageToday(ctx, site.ID)
		if err != nil {
			return err
		}
		if used+needed > site.QuotaCharsPerDay {
			return permanent("%s: this article needs %d characters and %d of today's %d are used", QuotaExceeded, needed, used, site.QuotaCharsPerDay)
		}
	}

	if limits.CharsPerMonth > 0 && limits.CharsThisMonth+needed > limits.CharsPerMonth {
		return permanent("%s: this article needs %d characters and %d of this month's %d are used",
			QuotaExceeded, needed, limits.CharsThisMonth, limits.CharsPerMonth)
	}

	began = time.Now()
	for i, c := range chunks {
		if cached[i] {
			continue
		}
		if t.synthesized > 0 {
			if waiting, err := w.Queue.HigherPriorityWaiting(ctx, job.Engine, job.Priority); err == nil && waiting {
				return errYield
			}
		}
		synthChars = utf8.RuneCountInString(c)
		if segments[i], err = w.segment(ctx, synth, i, c); err != nil {
			return err
		}
		t.synthesized++
		if i == 0 {
			t.firstChunk = time.Since(began)
		}
	}

	key := audio.RevisionKey(site.ID, rev.ID)
	size, err := synth.Stitch(ctx, segments, key)
	if err != nil {
		return err
	}
	return w.DB.Promote(ctx, site.ID, post.ID, rev.ID, key, size, audio.DurationMS(size))
}

func (w *Worker) segment(ctx context.Context, synth *audio.Synth, i int, chunk string) (audio.Segment, error) {
	for attempt := 1; ; attempt++ {
		seg, _, err := synth.Segment(ctx, i, chunk)
		var bad *tts.BadRequestError
		if errors.As(err, &bad) {
			return seg, permanent("chunk %d: %v", i, err)
		}
		if err == nil || ctx.Err() != nil || attempt == synthAttempts {
			return seg, err
		}
		select {
		case <-ctx.Done():
			return seg, ctx.Err()
		case <-time.After(time.Duration(attempt) * synthBackoff):
		}
	}
}

func (w *Worker) reject(ctx context.Context, post store.Post, reason string) error {
	if post.CurrentRevisionID == nil {
		post.Status, post.RejectReason = store.PostRejected, reason
	}
	if err := w.DB.SavePostFetch(ctx, post); err != nil {
		return err
	}
	return permanent("%s", reason)
}

func (w *Worker) redirect(ctx context.Context, site store.Site, post store.Post, job queue.Job, canonical string) error {
	u, err := url.Parse(canonical)
	if err != nil || !extract.AllowedHost(u.Hostname(), site.Domains) {
		return w.reject(ctx, post, "not an article: its canonical URL "+canonical+" is on another site")
	}
	target, _, err := w.Submit.Post(ctx, site, canonical)
	if errors.Is(err, store.ErrCapExceeded) {
		return permanent("%s: the site's daily cap on new posts is reached", QuotaExceeded)
	}
	if err != nil {
		return err
	}
	if target.Status == store.PostRedirected {
		return w.reject(ctx, post, "not an article: its canonical URL "+canonical+" points elsewhere again")
	}
	post.Status, post.CanonicalPostID, post.RejectReason = store.PostRedirected, &target.ID, ""
	if err := w.DB.SavePostFetch(ctx, post); err != nil {
		return err
	}
	if target.CurrentRevisionID != nil && job.Kind != queue.KindRevalidate {
		return nil
	}
	_, err = w.Submit.Enqueue(ctx, site, target.ID, job.Kind, job.Priority)
	return err
}

type SweepResult struct {
	Jobs      int64
	Revisions int
	Segments  int
}

func Sweep(ctx context.Context, db *store.DB, q *queue.Queue, blobs store.BlobStore, retention time.Duration) (SweepResult, error) {
	var res SweepResult
	cutoff := time.Now().Add(-retention)
	var err error
	if res.Jobs, err = q.DeleteFinished(ctx, cutoff); err != nil {
		return res, err
	}
	if err := db.DeleteExpiredSessions(ctx); err != nil {
		return res, err
	}
	revisions, err := db.StaleRevisions(ctx, cutoff)
	if err != nil {
		return res, err
	}
	for _, r := range revisions {
		if r.AudioKey != "" {
			if err := blobs.Delete(ctx, r.AudioKey); err != nil {
				return res, err
			}
		}
		if err := db.DeleteRevision(ctx, r.SiteID, r.ID); err != nil {
			return res, err
		}
		res.Revisions++
	}
	segments, err := db.OrphanSegments(ctx, cutoff)
	if err != nil {
		return res, err
	}
	for _, s := range segments {
		if err := blobs.Delete(ctx, s.BlobKey); err != nil {
			return res, err
		}
		if err := db.DeleteSegment(ctx, s); err != nil {
			return res, err
		}
		res.Segments++
	}
	return res, nil
}
