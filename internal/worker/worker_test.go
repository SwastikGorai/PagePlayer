package worker

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/audio"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
	"github.com/SwastikGorai/PagePlayer/internal/tts"
)

type fakeTTS struct {
	tts.TTSProvider
	mu     sync.Mutex
	calls  int
	onCall func(n int)
	fail   error
}

func (f *fakeTTS) Synthesize(ctx context.Context, req tts.SynthesizeRequest) (tts.SynthesizeResult, error) {
	f.mu.Lock()
	fail, hook := f.fail, f.onCall
	f.mu.Unlock()
	if fail != nil {
		return tts.SynthesizeResult{}, fail
	}
	res, err := f.TTSProvider.Synthesize(ctx, req)
	if err != nil {
		return res, err
	}
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	return res, nil
}

func (f *fakeTTS) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type env struct {
	t     *testing.T
	ctx   context.Context
	db    *store.DB
	q     *queue.Queue
	blobs *store.Mem
	tts   *fakeTTS
	w     *Worker
	site  store.Site
	srv   *httptest.Server
	mu    sync.Mutex
	pages map[string]string
}

func paragraph(n int) string {
	var b strings.Builder
	for s := 1; s <= 6; s++ {
		fmt.Fprintf(&b, "Paragraph %d sentence %d talks about the river and the old town library. ", n, s)
	}
	return strings.TrimSpace(b.String())
}

func article(title string, paragraphs ...string) string {
	return "<html><head><title>" + title + "</title></head><body><nav><a href='/'>Home</a></nav><article><h1>" + title +
		"</h1><p>" + strings.Join(paragraphs, "</p><p>") + "</p></article></body></html>"
}

func setup(t *testing.T) *env {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	db, _ := storetest.Open(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e := &env{t: t, ctx: ctx, db: db, q: queue.New(db.Pool), blobs: store.NewMem(), pages: map[string]string{}}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		body, ok := e.pages[r.URL.Path]
		e.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		etag := `"` + audio.Hash(body)[:12] + `"`
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, body)
	}))
	t.Cleanup(e.srv.Close)
	e.site = storetest.Site(t, db, "a")
	e.tts = &fakeTTS{TTSProvider: tts.NewFake(tts.FakeOptions{MaxChars: 200})}
	synthBackoff = time.Millisecond
	e.w = &Worker{
		ID: "w1", DB: db, Queue: e.q, Blobs: e.blobs,
		Pool:      NewPool(ctx, []Endpoint{{URL: "fake", Engine: "fake", Limit: 1, Provider: e.tts}}),
		Fetcher:   &extract.Fetcher{AllowPrivate: true},
		Extractor: extract.Readability{},
		Submit:    &Submitter{DB: db, Queue: e.q, DefaultCap: 200},
		Cfg: Config{MinWords: 50, Lease: time.Minute, PollInterval: time.Second, MaxAttempts: 2,
			RetryBackoff: time.Millisecond, Retention: time.Hour, SweepInterval: time.Hour},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return e
}

func (e *env) page(path, body string) {
	e.mu.Lock()
	e.pages[path] = body
	e.mu.Unlock()
}

func (e *env) enqueue(path, kind string, priority int) (store.Post, string) {
	e.t.Helper()
	post, id, err := e.w.Submit.Submit(e.ctx, e.site, e.srv.URL+path, kind, priority)
	if err != nil {
		e.t.Fatal(err)
	}
	return post, id
}

func (e *env) drain() {
	e.t.Helper()
	for i := 0; e.w.RunOnce(e.ctx); i++ {
		if i > 20 {
			e.t.Fatal("the queue never drained")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *env) post(id string) store.Post {
	e.t.Helper()
	p, err := e.db.PostByID(e.ctx, e.site.ID, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) job(id string) queue.Job {
	e.t.Helper()
	j, err := e.q.Get(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return j
}

func (e *env) current(postID string) store.Revision {
	e.t.Helper()
	p := e.post(postID)
	if p.CurrentRevisionID == nil {
		e.t.Fatalf("post %s has no current revision (status %s, %s)", p.URL, p.Status, p.RejectReason)
	}
	rev, err := e.db.RevisionByID(e.ctx, e.site.ID, *p.CurrentRevisionID)
	if err != nil {
		e.t.Fatal(err)
	}
	return rev
}

func TestGenerateThenRepeatThenEdit(t *testing.T) {
	e := setup(t)
	e.page("/post", article("River town", paragraph(1), paragraph(2), paragraph(3)))
	post, jobID := e.enqueue("/post", queue.KindGenerate, queue.PriorityVisitor)
	e.drain()

	rev := e.current(post.ID)
	if j := e.job(jobID); j.Status != queue.StatusDone || *j.RevisionID != rev.ID {
		t.Fatalf("job = %+v", j)
	}
	info, err := e.blobs.Head(e.ctx, rev.AudioKey)
	if err != nil || info.Size != rev.AudioBytes || rev.Status != store.RevisionReady || rev.DurationMS < 10_000 {
		t.Fatalf("stored audio: %+v, %v; revision %+v", info, err, rev)
	}
	chunks := len(rev.ChunkHashes)
	if e.tts.count() != chunks || chunks < 6 {
		t.Fatalf("%d TTS calls for %d chunks", e.tts.count(), chunks)
	}
	if segs, _ := e.db.ReadySegments(e.ctx, e.site.ID, rev.ID); len(segs) != chunks {
		t.Fatalf("%d ready segments, want %d", len(segs), chunks)
	}
	if p := e.post(post.ID); p.Title != "River town" || p.Status != store.PostOK || p.LastFetchedAt == nil || p.ETag == "" {
		t.Fatalf("post = %+v", p)
	}

	e.enqueue("/post", queue.KindGenerate, queue.PriorityVisitor)
	e.drain()
	if e.tts.count() != chunks {
		t.Fatalf("a repeat request made %d TTS calls", e.tts.count()-chunks)
	}
	_, revalidate := e.enqueue("/post", queue.KindRevalidate, queue.PriorityRevalidate)
	e.drain()
	if j := e.job(revalidate); j.Status != queue.StatusDone || j.RevisionID != nil || e.tts.count() != chunks {
		t.Fatalf("an unchanged revalidate did more than a conditional GET: %+v", j)
	}

	edited := strings.Replace(paragraph(2), "sentence 3 talks", "sentence 3 now whispers", 1)
	e.page("/post", article("River town", paragraph(1), edited, paragraph(3)))
	e.enqueue("/post", queue.KindRevalidate, queue.PriorityRevalidate)
	e.drain()
	next := e.current(post.ID)
	changed := 0
	old := map[string]bool{}
	for _, h := range rev.ChunkHashes {
		old[h] = true
	}
	for _, h := range next.ChunkHashes {
		if !old[h] {
			changed++
		}
	}
	if next.ID == rev.ID || changed == 0 || changed > 3 || e.tts.count() != chunks+changed {
		t.Fatalf("edit regenerated %d chunks with %d TTS calls (of %d chunks)", changed, e.tts.count()-chunks, chunks)
	}
	if prev, _ := e.db.RevisionByID(e.ctx, e.site.ID, rev.ID); prev.SupersededAt == nil {
		t.Fatal("the old revision was not superseded")
	}
}

func TestRevalidateAfterVoiceChangeRegenerates(t *testing.T) {
	e := setup(t)
	e.page("/post", article("River town", paragraph(1), paragraph(2)))
	post, _ := e.enqueue("/post", queue.KindGenerate, queue.PriorityVisitor)
	e.drain()
	old := e.current(post.ID)
	calls := e.tts.count()

	// Same page (the test server still answers 304 to the stored ETag), new voice:
	// a revalidate must not let the 304 drop the voice change.
	e.site.Speed = 1.25
	e.site, _ = e.db.UpdateSite(e.ctx, e.site)
	e.enqueue("/post", queue.KindRevalidate, queue.PriorityRevalidate)
	e.drain()
	cur := e.current(post.ID)
	if cur.ID == old.ID || cur.VoiceProfile == old.VoiceProfile || e.tts.count() != calls+len(old.ChunkHashes) {
		t.Fatalf("voice change + unchanged page did not regenerate: cur %+v, tts %d -> %d", cur, calls, e.tts.count())
	}
}

func TestInterruptedJobResumesFromCache(t *testing.T) {
	e := setup(t)
	e.page("/post", article("River town", paragraph(1), paragraph(2), paragraph(3)))
	post, jobID := e.enqueue("/post", queue.KindGenerate, queue.PriorityVisitor)

	ctx, kill := context.WithCancel(e.ctx)
	e.tts.onCall = func(n int) {
		if n == 2 {
			kill()
		}
	}
	e.w.RunOnce(ctx)
	if j := e.job(jobID); j.Status != queue.StatusQueued || j.Attempts != 0 {
		t.Fatalf("an interrupted job should be queued again: %+v", j)
	}
	if e.post(post.ID).CurrentRevisionID != nil {
		t.Fatal("a half-made revision was promoted")
	}
	e.tts.onCall = nil
	e.drain()
	if rev := e.current(post.ID); e.tts.count() > len(rev.ChunkHashes)+1 {
		t.Fatalf("%d TTS calls for %d chunks after a restart: finished segments were not reused", e.tts.count(), len(rev.ChunkHashes))
	}
}

func TestLowPriorityJobYieldsBetweenChunks(t *testing.T) {
	e := setup(t)
	e.page("/long", article("Long read", paragraph(1), paragraph(2), paragraph(3)))
	e.page("/visitor", article("Visitor wants this", paragraph(4)))
	long, longJob := e.enqueue("/long", queue.KindGenerate, queue.PriorityPrewarm)

	var visitor store.Post
	e.tts.onCall = func(n int) {
		if n == 2 {
			visitor, _ = e.enqueue("/visitor", queue.KindGenerate, queue.PriorityVisitor)
		}
	}
	e.w.RunOnce(e.ctx)
	if j := e.job(longJob); j.Status != queue.StatusQueued || e.tts.count() != 2 {
		t.Fatalf("the long job did not yield after the chunk in flight: %+v, %d calls", j, e.tts.count())
	}
	e.w.RunOnce(e.ctx)
	if e.post(long.ID).CurrentRevisionID != nil {
		t.Fatal("the long job finished before the visitor's")
	}
	visitorChunks := len(e.current(visitor.ID).ChunkHashes)
	e.drain()
	if total := len(e.current(long.ID).ChunkHashes) + visitorChunks; e.tts.count() != total {
		t.Fatalf("%d TTS calls for %d chunks: finished chunks were not reused", e.tts.count(), total)
	}
}

func TestPagesThatMustNotCostTTS(t *testing.T) {
	e := setup(t)
	body := article("River town", paragraph(1), paragraph(2))
	e.page("/post", strings.Replace(body, "<title>", `<link rel="canonical" href="`+e.srv.URL+`/post"><title>`, 1))
	e.page("/short", article("Tiny", "Nothing much here."))
	e.page("/elsewhere", strings.Replace(body, "<title>", `<link rel="canonical" href="https://other.example.net/post"><title>`, 1))

	_, canonicalJob := e.enqueue("/post", queue.KindGenerate, 0)
	e.drain()
	calls := e.tts.count()
	if calls == 0 {
		t.Fatal("the canonical post was not generated")
	}

	junk1, j1 := e.enqueue("/post?a=1", queue.KindGenerate, 0)
	junk2, _ := e.enqueue("/post?a=2&utm_source=x", queue.KindGenerate, 0)
	missing, j404 := e.enqueue("/missing", queue.KindGenerate, 0)
	short, _ := e.enqueue("/short", queue.KindGenerate, 0)
	elsewhere, _ := e.enqueue("/elsewhere", queue.KindGenerate, 0)
	e.drain()

	if e.tts.count() != calls {
		t.Fatalf("%d TTS calls were spent on junk pages", e.tts.count()-calls)
	}
	target := e.job(canonicalJob).PostID
	for _, p := range []store.Post{junk1, junk2} {
		got := e.post(p.ID)
		if got.Status != store.PostRedirected || got.CanonicalPostID == nil || *got.CanonicalPostID != target {
			t.Fatalf("%s was not folded into its canonical post: %+v", p.URL, got)
		}
	}
	if j := e.job(j1); j.Status != queue.StatusDone {
		t.Fatalf("redirected job = %+v", j)
	}
	for _, p := range []store.Post{missing, short, elsewhere} {
		if got := e.post(p.ID); got.Status != store.PostRejected || !strings.Contains(got.RejectReason, "not an article") {
			t.Fatalf("%s was not rejected: %+v", p.URL, got)
		}
	}
	if j := e.job(j404); j.Status != queue.StatusFailed || !strings.Contains(j.Error, "status 404") {
		t.Fatalf("a broken URL must end in a readable failure: %+v", j)
	}
}

func TestCapsAndQuota(t *testing.T) {
	e := setup(t)
	e.site.MaxNewPostsPerDay, e.site.QuotaCharsPerDay, e.site.Status = 2, 100, store.SiteActive
	site, err := e.db.UpdateSite(e.ctx, e.site)
	if err != nil {
		t.Fatal(err)
	}
	e.site = site
	e.page("/1", article("River town", paragraph(1), paragraph(2)))
	post, jobID := e.enqueue("/1", queue.KindGenerate, 0)
	e.enqueue("/2", queue.KindGenerate, 0)
	if _, _, err := e.w.Submit.Submit(e.ctx, e.site, e.srv.URL+"/3", queue.KindGenerate, 0); err != store.ErrCapExceeded {
		t.Fatalf("third new post of the day: %v", err)
	}
	if _, _, err := e.w.Submit.Submit(e.ctx, e.site, "https://evil.example.org/x", queue.KindGenerate, 0); err == nil {
		t.Fatal("a URL on an unregistered domain was accepted")
	}
	e.drain()
	j := e.job(jobID)
	if j.Status != queue.StatusFailed || !strings.HasPrefix(j.Error, QuotaExceeded) || e.tts.count() != 0 {
		t.Fatalf("over-quota job = %+v with %d TTS calls", j, e.tts.count())
	}
	if rev, _ := e.db.RevisionByID(e.ctx, e.site.ID, *j.RevisionID); rev.Status != store.RevisionFailed || e.post(post.ID).CurrentRevisionID != nil {
		t.Fatalf("revision = %+v", rev)
	}

	e.site.Status = store.SiteSuspended
	e.site, _ = e.db.UpdateSite(e.ctx, e.site)
	if _, _, err := e.w.Submit.Submit(e.ctx, e.site, e.srv.URL+"/1", queue.KindGenerate, 0); err != ErrSuspended {
		t.Fatalf("a suspended site got a job: %v", err)
	}
}

func TestTTSFailureRetriesThenFailsReadably(t *testing.T) {
	e := setup(t)
	e.page("/post", article("River town", paragraph(1)))
	post, jobID := e.enqueue("/post", queue.KindGenerate, 0)
	e.tts.fail = &tts.UpstreamError{Status: 500, Body: "model crashed"}
	e.w.RunOnce(e.ctx)
	if j := e.job(jobID); j.Status != queue.StatusQueued || j.Attempts != 1 {
		t.Fatalf("after the first failure: %+v", j)
	}
	time.Sleep(20 * time.Millisecond)
	e.drain()
	j := e.job(jobID)
	if j.Status != queue.StatusFailed || !strings.Contains(j.Error, "model crashed") {
		t.Fatalf("job = %+v", j)
	}
	if rev, _ := e.db.RevisionByID(e.ctx, e.site.ID, *j.RevisionID); rev.Status != store.RevisionFailed || !strings.Contains(rev.Error, "model crashed") {
		t.Fatalf("revision = %+v", rev)
	}

	e.tts.fail = nil
	e.enqueue("/post", queue.KindGenerate, 0)
	e.drain()
	if rev := e.current(post.ID); rev.Status != store.RevisionReady || rev.Error != "" {
		t.Fatalf("a later attempt did not recover: %+v", rev)
	}
}

func TestSweepAfterVoiceChange(t *testing.T) {
	e := setup(t)
	e.page("/post", article("River town", paragraph(1), paragraph(2)))
	post, _ := e.enqueue("/post", queue.KindGenerate, 0)
	e.drain()
	old := e.current(post.ID)
	oldBlobs := e.blobs.Len()

	e.site.Speed = 1.25
	e.site, _ = e.db.UpdateSite(e.ctx, e.site)
	e.enqueue("/post", queue.KindGenerate, 0)
	e.drain()
	cur := e.current(post.ID)
	if cur.ID == old.ID || cur.VoiceProfile == old.VoiceProfile || e.blobs.Len() != 2*oldBlobs {
		t.Fatalf("the voice change did not regenerate: %+v", cur)
	}

	if res, err := Sweep(e.ctx, e.db, e.q, e.blobs, time.Hour); err != nil || res.Revisions != 0 || res.Segments != 0 {
		t.Fatalf("a sweep inside the retention window deleted things: %+v, %v", res, err)
	}
	res, err := Sweep(e.ctx, e.db, e.q, e.blobs, -time.Hour)
	if err != nil || res.Revisions != 1 || res.Segments != len(old.ChunkHashes) || res.Jobs != 2 {
		t.Fatalf("sweep = %+v, %v", res, err)
	}
	if _, err := e.blobs.Head(e.ctx, old.AudioKey); err != store.ErrNotFound {
		t.Fatalf("the old audio is still stored: %v", err)
	}
	if e.blobs.Len() != oldBlobs {
		t.Fatalf("%d blobs left, want %d", e.blobs.Len(), oldBlobs)
	}
	if _, err := e.blobs.Head(e.ctx, cur.AudioKey); err != nil {
		t.Fatalf("the current audio is gone: %v", err)
	}
	if res, err := Sweep(e.ctx, e.db, e.q, e.blobs, -time.Hour); err != nil || res.Revisions+res.Segments != 0 {
		t.Fatalf("a second sweep is not a no-op: %+v, %v", res, err)
	}
}

func TestPoolRoutesAroundBusyAndOverloadedEndpoints(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	slotWait = time.Millisecond
	busy := &fakeTTS{TTSProvider: tts.NewFake(tts.FakeOptions{}), fail: &tts.OverloadedError{RetryAfter: time.Hour}}
	free := &fakeTTS{TTSProvider: tts.NewFake(tts.FakeOptions{Delay: 20 * time.Millisecond})}
	p := NewPool(ctx, []Endpoint{
		{URL: "busy", Engine: "fake", Limit: 1, Provider: busy},
		{URL: "free", Engine: "fake", Limit: 2, Provider: free},
		{URL: "other", Engine: "slow", Limit: 1, Provider: tts.NewFake(tts.FakeOptions{})},
	})
	if p.Capacity("fake") != 3 || p.Capacity("slow") != 1 || len(p.Engines()) != 2 {
		t.Fatalf("capacity %d/%d", p.Capacity("fake"), p.Capacity("slow"))
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.Speaker("fake").Synthesize(ctx, tts.SynthesizeRequest{Text: "hello"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if free.count() != 6 {
		t.Fatalf("the free endpoint served %d of 6 requests", free.count())
	}
	if _, err := p.Speaker("missing").Synthesize(ctx, tts.SynthesizeRequest{Text: "x"}); err == nil {
		t.Fatal("an engine with no endpoint must fail at once")
	}
}

func TestPrewarmQueuesNewAndChangedPosts(t *testing.T) {
	e := setup(t)
	sitemapDelay = time.Millisecond
	e.page("/old", article("River town", paragraph(1)))
	old, _ := e.enqueue("/old", queue.KindGenerate, 0)
	e.enqueue("/edited", queue.KindGenerate, 0)
	e.page("/edited", article("Edited later", paragraph(2)))
	e.drain()
	calls := e.tts.count()

	e.page("/sitemap.xml", `<sitemapindex><sitemap><loc>`+e.srv.URL+`/posts.xml</loc></sitemap></sitemapindex>`)
	e.page("/posts.xml", `<urlset>
		<url><loc>`+e.srv.URL+`/old</loc><lastmod>2001-01-01</lastmod></url>
		<url><loc>`+e.srv.URL+`/edited</loc><lastmod>`+time.Now().Add(time.Hour).Format(time.RFC3339)+`</lastmod></url>
		<url><loc>`+e.srv.URL+`/new?utm_source=sitemap</loc></url>
		<url><loc>https://other.example.net/x</loc></url>
		<url><loc>::bad::</loc></url></urlset>`)
	e.site.SitemapURL = e.srv.URL + "/sitemap.xml"

	res, err := Prewarm(e.ctx, e.w.Submit, e.w.Fetcher, e.site)
	if err != nil || res.Queued != 2 || res.Skipped != 1 || res.Rejected != 2 || res.CapReached {
		t.Fatalf("prewarm = %+v, %v", res, err)
	}
	if res.Estimate(1) != 10*time.Minute || res.Estimate(2) != 5*time.Minute {
		t.Fatalf("estimate = %v", res.Estimate(1))
	}
	queued := 0
	jobs, _ := e.q.ListBySite(e.ctx, e.site.ID, 100)
	for _, j := range jobs {
		if j.Status == queue.StatusQueued {
			queued++
			if j.Priority != queue.PriorityPrewarm || j.PostID == old.ID {
				t.Fatalf("prewarm job = %+v", j)
			}
		}
	}
	if queued != 2 || e.tts.count() != calls {
		t.Fatalf("%d queued jobs", queued)
	}
	if again, _ := Prewarm(e.ctx, e.w.Submit, e.w.Fetcher, e.site); again.Queued != 1 || again.Skipped != 2 || len(jobsOf(e)) != len(jobs) {
		t.Fatalf("a second crawl duplicated jobs: %+v", again)
	}
}

func jobsOf(e *env) []queue.Job {
	jobs, _ := e.q.ListBySite(e.ctx, e.site.ID, 100)
	return jobs
}
