package service

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/audio"
	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

const (
	StatusReady     = "ready"
	StatusPreparing = "preparing"
	StatusFailed    = "failed"
	StatusNone      = "none"
)

type Segment struct {
	Index      int    `json:"index"`
	URL        string `json:"url"`
	DurationMS int    `json:"duration_ms"`
}

type Result struct {
	Status     string    `json:"status"`
	Mode       string    `json:"mode,omitempty"`
	AudioURL   string    `json:"audio_url,omitempty"`
	DurationMS int       `json:"duration_ms,omitempty"`
	Title      string    `json:"title,omitempty"`
	Stale      bool      `json:"stale,omitempty"`
	JobID      string    `json:"job_id,omitempty"`
	Segments   []Segment `json:"segments,omitempty"`
	GapMS      int       `json:"gap_ms,omitempty"`
	Chunks     int       `json:"chunks,omitempty"`
	Engine     string    `json:"engine,omitempty"`
	Voice      string    `json:"voice,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type Queued struct {
	JobID  string `json:"job_id"`
	PostID string `json:"post_id"`
}

func failure(reason string) Result {
	if strings.HasPrefix(reason, worker.QuotaExceeded) {
		return Result{Status: worker.QuotaExceeded, Error: reason}
	}
	return Result{Status: StatusFailed, Error: reason}
}

const capReached = worker.QuotaExceeded + ": the site's daily cap on new posts is reached"

func (s *Service) mode(site store.Site) string {
	if s.Cfg.PlaybackMode != config.PlaybackAuto && s.Cfg.PlaybackMode != "" {
		return string(s.Cfg.PlaybackMode)
	}
	return string(config.PlaybackModeFor(site.Engine))
}

func (s *Service) audioURL(key string) string {
	return strings.TrimRight(s.Cfg.AudioBaseURL, "/") + "/" + key
}

// voiceMatches reports whether a revision was rendered with the voice profile the
// site would use now. Unknown (no pool, engine down, voice unserved) counts as
// matching: serving ready audio beats failing resolve on a TTS probe, and the
// worker re-checks the profile before synthesizing.
func (s *Service) voiceMatches(site store.Site, profile string) bool {
	if s.Pool == nil {
		return true
	}
	info, voices, err := s.Pool.Describe(site.Engine)
	if err != nil {
		return true
	}
	want, err := audio.ProfileFor(info, voices, site.Voice, site.Speed)
	return err != nil || want.String() == profile
}

func unverified(site store.Site, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err == nil && slices.Contains(site.PendingDomains, strings.ToLower(u.Hostname())) {
		return fail(Forbidden, "this domain is not verified yet: open your dashboard and press Check my page")
	}
	return nil
}

func checkOrigin(site store.Site, origin string) error {
	if origin == "" {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || len(site.Domains) == 0 || !extract.AllowedHost(u.Hostname(), site.Domains) {
		if err := unverified(site, origin); err != nil {
			return err
		}
		return fail(Forbidden, "this origin is not registered for the site")
	}
	return nil
}

func (s *Service) post(ctx context.Context, site store.Site, rawURL string) (store.Post, error) {
	post, _, err := s.Submit.Post(ctx, site, rawURL)
	switch {
	case errors.Is(err, worker.ErrDomain):
		if err := unverified(site, rawURL); err != nil {
			return post, err
		}
		return post, fail(Forbidden, err.Error())
	case errors.Is(err, worker.ErrSuspended):
		return post, fail(Forbidden, err.Error())
	case errors.Is(err, extract.ErrInvalidURL):
		return post, fail(Invalid, err.Error())
	}
	return post, err
}

func (s *Service) Resolve(ctx context.Context, siteKey, rawURL, origin string) (Result, error) {
	site, err := s.DB.SiteByKey(ctx, siteKey)
	if errors.Is(err, store.ErrNoRow) {
		return Result{}, fail(Unauthorized, "unknown site key")
	}
	if err != nil {
		return Result{}, err
	}
	if err := checkOrigin(site, origin); err != nil {
		return Result{}, err
	}
	post, err := s.post(ctx, site, rawURL)
	if errors.Is(err, store.ErrCapExceeded) {
		return failure(capReached), nil
	}
	if err != nil {
		return Result{}, err
	}
	return s.resolvePost(ctx, site, post, true)
}

func (s *Service) resolvePost(ctx context.Context, site store.Site, post store.Post, enqueue bool) (Result, error) {
	if post.Status == store.PostRedirected && post.CanonicalPostID != nil {
		target, err := s.DB.PostByID(ctx, site.ID, *post.CanonicalPostID)
		if err != nil {
			return Result{}, err
		}
		post = target
	}
	stale := post.Dirty || post.LastFetchedAt == nil || time.Since(*post.LastFetchedAt) > s.Cfg.RevalidateTTL

	if post.CurrentRevisionID != nil {
		rev, err := s.DB.RevisionByID(ctx, site.ID, *post.CurrentRevisionID)
		if err != nil {
			return Result{}, err
		}
		if s.voiceMatches(site, rev.VoiceProfile) {
			res := Result{Status: StatusReady, Mode: s.mode(site), AudioURL: s.audioURL(rev.AudioKey), DurationMS: rev.DurationMS, Title: post.Title, Engine: site.Engine, Voice: site.Voice}
			if stale && enqueue {
				if _, err := s.Submit.Enqueue(ctx, site, post.ID, queue.KindRevalidate, queue.PriorityRevalidate); err != nil {
					return Result{}, err
				}
				res.Stale = true
			}
			return res, nil
		}
		// The site's voice, engine or speed changed since this revision was
		// rendered: fall through and regenerate instead of serving the old voice.
	}

	latest, err := s.Queue.Latest(ctx, site.ID, post.ID)
	switch {
	case errors.Is(err, queue.ErrNoJob):
	case err != nil:
		return Result{}, err
	case latest.Status == queue.StatusQueued || latest.Status == queue.StatusRunning:
		if enqueue {
			if _, err := s.Submit.Enqueue(ctx, site, post.ID, queue.KindGenerate, queue.PriorityVisitor); err != nil {
				return Result{}, err
			}
		}
		return s.preparing(ctx, site, latest)
	case latest.Status == queue.StatusFailed && latest.FinishedAt != nil && time.Since(*latest.FinishedAt) < failedCooldown:
		return failure(latest.Error), nil
	}
	if post.Status == store.PostRejected && !stale {
		return failure(post.RejectReason), nil
	}
	if !enqueue {
		return failure("no audio was produced for this page"), nil
	}
	id, err := s.Submit.Enqueue(ctx, site, post.ID, queue.KindGenerate, queue.PriorityVisitor)
	if err != nil {
		return Result{}, err
	}
	return Result{Status: StatusPreparing, Mode: s.mode(site), JobID: id, Engine: site.Engine, Voice: site.Voice}, nil
}

func (s *Service) preparing(ctx context.Context, site store.Site, job queue.Job) (Result, error) {
	res := Result{Status: StatusPreparing, Mode: s.mode(site), JobID: job.ID, GapMS: audio.GapMS, Engine: site.Engine, Voice: site.Voice}
	if job.RevisionID == nil {
		return res, nil
	}
	rev, err := s.DB.RevisionByID(ctx, site.ID, *job.RevisionID)
	if err != nil {
		return res, err
	}
	res.Chunks = len(rev.ChunkHashes)
	segments, err := s.DB.ReadySegments(ctx, site.ID, *job.RevisionID)
	if err != nil {
		return res, err
	}
	for _, seg := range segments {
		res.Segments = append(res.Segments, Segment{seg.Index, s.audioURL(seg.BlobKey), audio.DurationMS(seg.Bytes)})
	}
	return res, nil
}

func (s *Service) Lookup(ctx context.Context, siteKey, rawURL, origin string) (Result, error) {
	site, err := s.DB.SiteByKey(ctx, siteKey)
	if errors.Is(err, store.ErrNoRow) {
		return Result{}, fail(Unauthorized, "unknown site key")
	}
	if err != nil {
		return Result{}, err
	}
	if err := checkOrigin(site, origin); err != nil {
		return Result{}, err
	}
	res := Result{Status: StatusNone, Engine: site.Engine, Voice: site.Voice}
	normalized, err := extract.NormalizeURL(rawURL)
	if err != nil {
		return res, nil
	}
	post, err := s.DB.PostByURL(ctx, site.ID, normalized)
	if err == nil && post.Status == store.PostRedirected && post.CanonicalPostID != nil {
		post, err = s.DB.PostByID(ctx, site.ID, *post.CanonicalPostID)
	}
	if errors.Is(err, store.ErrNoRow) || (err == nil && post.CurrentRevisionID == nil) {
		return res, nil
	}
	if err != nil {
		return Result{}, err
	}
	rev, err := s.DB.RevisionByID(ctx, site.ID, *post.CurrentRevisionID)
	if err != nil {
		return Result{}, err
	}
	res.Status, res.DurationMS = StatusReady, rev.DurationMS
	return res, nil
}

func (s *Service) Job(ctx context.Context, id, origin string) (Result, error) {
	if err := checkID(id); err != nil {
		return Result{}, err
	}
	job, err := s.Queue.Get(ctx, id)
	if err != nil {
		return Result{}, lookup(err)
	}
	site, err := s.DB.SiteByID(ctx, job.SiteID)
	if err != nil {
		return Result{}, lookup(err)
	}
	if err := checkOrigin(site, origin); err != nil {
		return Result{}, err
	}
	switch job.Status {
	case queue.StatusQueued, queue.StatusRunning:
		return s.preparing(ctx, site, job)
	case queue.StatusFailed:
		return failure(job.Error), nil
	}
	post, err := s.DB.PostByID(ctx, site.ID, job.PostID)
	if err != nil {
		return Result{}, lookup(err)
	}
	return s.resolvePost(ctx, site, post, false)
}

func (s *Service) Revalidate(ctx context.Context, siteID, secret, rawURL string) (Queued, error) {
	denied := fail(Unauthorized, "invalid site secret")
	if checkID(siteID) != nil {
		return Queued{}, denied
	}
	site, err := s.DB.SiteByID(ctx, siteID)
	if errors.Is(err, store.ErrNoRow) || (err == nil && !sameSecret(hashSecret(secret), site.SecretHash)) {
		return Queued{}, denied
	}
	if err != nil {
		return Queued{}, err
	}
	return s.revalidatePost(ctx, site, rawURL)
}

// RevalidateSite is Revalidate without the site secret, for callers already
// authenticated as the site's owner (dashboard) or the operator (console);
// the routes carrying it enforce that.
func (s *Service) RevalidateSite(ctx context.Context, siteID, rawURL string) (Queued, error) {
	site, err := s.Site(ctx, siteID)
	if err != nil {
		return Queued{}, err
	}
	return s.revalidatePost(ctx, site, rawURL)
}

func (s *Service) revalidatePost(ctx context.Context, site store.Site, rawURL string) (Queued, error) {
	post, err := s.post(ctx, site, rawURL)
	if errors.Is(err, store.ErrCapExceeded) {
		return Queued{}, fail(TooMany, capReached)
	}
	if err != nil {
		return Queued{}, err
	}
	kind := queue.KindGenerate
	if post.CurrentRevisionID != nil {
		kind = queue.KindRevalidate
	}
	if err := s.DB.MarkPostDirty(ctx, site.ID, post.ID); err != nil {
		return Queued{}, err
	}
	jobID, err := s.Submit.Enqueue(ctx, site, post.ID, kind, queue.PriorityRevalidate)
	return Queued{JobID: jobID, PostID: post.ID}, err
}

func (s *Service) Audio(ctx context.Context, key string, opts store.GetOptions) (*store.Object, error) {
	if (!strings.HasPrefix(key, "seg/") && !strings.HasPrefix(key, "rev/") && !strings.HasPrefix(key, "art/")) || store.ValidKey(key) != nil {
		return nil, errNotFound
	}
	obj, err := s.Blobs.Get(ctx, key, opts)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errNotFound
	}
	return obj, err
}
