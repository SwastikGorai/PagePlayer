package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/audio"
	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/service"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
	"github.com/SwastikGorai/PagePlayer/internal/tts"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

var ctx = context.Background()

type env struct {
	t    *testing.T
	s    *service.Service
	srv  *httptest.Server
	adm  *httptest.Server
	site store.Site
	blob *store.Mem
}

func setup(t *testing.T) *env {
	db, _ := storetest.Open(t)
	q := queue.New(db.Pool)
	blobs := store.NewMem()
	s := &service.Service{
		DB: db, Queue: q, Blobs: blobs, Submit: &worker.Submitter{DB: db, Queue: q, DefaultCap: 3},
		Fetcher: &extract.Fetcher{AllowPrivate: true},
		Cfg: service.Config{PublicBaseURL: "http://pod.test", AudioBaseURL: "http://audio.test/audio", PlaybackMode: "auto",
			RevalidateTTL: time.Hour, Version: "test", SignupMode: "open", SessionTTL: time.Hour},
	}
	public, admin := routers(s, "admin-token")
	e := &env{t: t, s: s, srv: httptest.NewServer(public), adm: httptest.NewServer(admin), blob: blobs}
	t.Cleanup(e.srv.Close)
	t.Cleanup(e.adm.Close)
	status, body := e.call("POST", "/admin/sites", "admin-token", `{"slug":"blog","name":"Blog","domains":["blog.test"],"engine":"kokoro"}`)
	if status != http.StatusCreated {
		t.Fatal(status, body)
	}
	e.site, _ = db.SiteBySlug(ctx, "blog")
	return e
}

func newPlainServer(t *testing.T) (string, string) {
	public, admin := routers(&service.Service{}, "")
	srv, adm := httptest.NewServer(public), httptest.NewServer(admin)
	t.Cleanup(srv.Close)
	t.Cleanup(adm.Close)
	return srv.URL, adm.URL
}

func routers(s *service.Service, adminToken string) (http.Handler, http.Handler) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, cfg := NewHandlers(s, log), RouterConfig{AdminToken: adminToken}
	return NewRouter(h, cfg, log), NewAdminRouter(h, cfg, log)
}

func (e *env) request(method, path, token, body string, headers ...string) *http.Response {
	e.t.Helper()
	base := e.srv.URL
	if strings.HasPrefix(path, "/admin/") {
		base = e.adm.URL
	}
	req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func (e *env) call(method, path, token, body string, headers ...string) (int, map[string]any) {
	e.t.Helper()
	resp := e.request(method, path, token, body, headers...)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		var list []any
		json.Unmarshal(raw, &list)
		out["list"] = list
	} else {
		json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

func (e *env) resolve(url string, headers ...string) (int, map[string]any) {
	e.t.Helper()
	return e.call("POST", "/v1/resolve", "", `{"site_key":"`+e.site.SiteKey+`","url":"`+url+`"}`, headers...)
}

func (e *env) jobs() []queue.Job {
	jobs, err := e.s.Queue.ListBySite(ctx, e.site.ID, 100)
	if err != nil {
		e.t.Fatal(err)
	}
	return jobs
}

func (e *env) finish(jobID string, segments int) store.Revision {
	e.t.Helper()
	job, err := e.s.Queue.Claim(ctx, "kokoro", "w", time.Minute)
	if err != nil || job.ID != jobID {
		e.t.Fatalf("claim = %+v, %v", job, err)
	}
	rev, _ := e.s.DB.FindOrCreateRevision(ctx, e.site.ID, job.PostID, "hash", "vp")
	e.s.Queue.SetRevision(ctx, job.ID, "w", rev.ID)
	hashes := []string{"c0", "c1", "c2"}
	e.s.DB.SetRevisionChunks(ctx, e.site.ID, rev.ID, hashes)
	for i := range segments {
		key := "seg/" + e.site.ID + "/vp/" + hashes[i] + ".mp3"
		e.blob.Put(ctx, key, bytes.Repeat([]byte{byte(i)}, 6000), "audio/mpeg")
		e.s.DB.PutSegment(ctx, store.Segment{SiteID: e.site.ID, VoiceProfile: "vp", ChunkHash: hashes[i], BlobKey: key, Bytes: 6000}, 10)
	}
	if segments < len(hashes) {
		return rev
	}
	post, _ := e.s.DB.PostByID(ctx, e.site.ID, job.PostID)
	post.Status, post.Title = store.PostOK, "Hello"
	e.s.DB.SavePostFetch(ctx, post)
	key := "rev/" + e.site.ID + "/" + rev.ID + ".mp3"
	e.blob.Put(ctx, key, []byte("0123456789"), "audio/mpeg")
	if err := e.s.DB.Promote(ctx, e.site.ID, job.PostID, rev.ID, key, 10, 3000); err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.Queue.Complete(ctx, job.ID, "w"); err != nil {
		e.t.Fatal(err)
	}
	return rev
}

func TestResolveLifecycle(t *testing.T) {
	e := setup(t)
	const url = "https://blog.test/post"

	ids := make(chan any, 20)
	for range 20 {
		go func() {
			status, body := e.resolve(url + "?utm_source=feed")
			if status != 200 || body["status"] != "preparing" || body["mode"] != "progressive" {
				t.Errorf("first visit = %d %v", status, body)
			}
			ids <- body["job_id"]
		}()
	}
	if status, body := e.call("GET", "/v1/lookup?site_key="+e.site.SiteKey+"&url="+url, "", ""); status != 200 || body["status"] != "none" || body["engine"] != "kokoro" {
		t.Fatalf("lookup before any audio = %d %v", status, body)
	}
	if status, _ := e.call("GET", "/v1/lookup?site_key=pk_nope&url="+url, "", ""); status != 401 {
		t.Fatalf("lookup with an unknown key = %d", status)
	}
	jobID := (<-ids).(string)
	for range 19 {
		if id := <-ids; id != jobID {
			t.Fatalf("concurrent visitors got different jobs: %v, %v", jobID, id)
		}
	}
	if len(e.jobs()) != 1 {
		t.Fatalf("%d jobs", len(e.jobs()))
	}

	if status, body := e.call("GET", "/v1/jobs/"+jobID, "", ""); status != 200 || body["status"] != "preparing" || body["segments"] != nil {
		t.Fatalf("queued job = %d %v", status, body)
	}
	job, _ := e.s.Queue.Claim(ctx, "kokoro", "w", time.Minute)
	rev, _ := e.s.DB.FindOrCreateRevision(ctx, e.site.ID, job.PostID, "partial", "vp")
	e.s.Queue.SetRevision(ctx, job.ID, "w", rev.ID)
	e.s.DB.SetRevisionChunks(ctx, e.site.ID, rev.ID, []string{"p0", "p1"})
	e.s.DB.PutSegment(ctx, store.Segment{SiteID: e.site.ID, VoiceProfile: "vp", ChunkHash: "p0", BlobKey: "seg/x/p0.mp3", Bytes: 12000}, 10)
	_, body := e.call("GET", "/v1/jobs/"+jobID, "", "")
	segs, _ := body["segments"].([]any)
	if body["chunks"] != 2.0 {
		t.Fatalf("running job chunks = %v", body["chunks"])
	}
	if len(segs) != 1 || segs[0].(map[string]any)["url"] != "http://audio.test/audio/seg/x/p0.mp3" || segs[0].(map[string]any)["duration_ms"] != 2000.0 {
		t.Fatalf("running job = %v", body)
	}
	e.s.Queue.Requeue(ctx, job.ID, "w")

	done := e.finish(jobID, 3)
	want := "http://audio.test/audio/rev/" + e.site.ID + "/" + done.ID + ".mp3"
	if _, body := e.call("GET", "/v1/jobs/"+jobID, "", ""); body["status"] != "ready" || body["audio_url"] != want {
		t.Fatalf("finished job = %v", body)
	}
	for range 5 {
		if _, body := e.resolve(url); body["status"] != "ready" || body["audio_url"] != want || body["stale"] != nil || body["title"] != "Hello" || body["engine"] != "kokoro" {
			t.Fatalf("ready = %v", body)
		}
	}
	if _, body := e.call("GET", "/v1/lookup?site_key="+e.site.SiteKey+"&url="+url+"%3Futm_source%3Dfeed", "", ""); body["status"] != "ready" || body["duration_ms"] == nil || body["audio_url"] != nil {
		t.Fatalf("lookup of a ready post = %v", body)
	}
	if _, body := e.call("GET", "/v1/lookup?site_key="+e.site.SiteKey+"&url=https://blog.test/never-seen", "", ""); body["status"] != "none" {
		t.Fatalf("lookup of an unknown page = %v", body)
	}
	var posts int
	e.s.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM posts`).Scan(&posts)
	if len(e.jobs()) != 1 || posts != 1 {
		t.Fatalf("resolving a fresh ready post or looking one up made work: %d jobs, %d posts", len(e.jobs()), posts)
	}

	e.s.DB.Pool.Exec(ctx, `UPDATE posts SET last_fetched_at = now() - interval '2 hours'`)
	for range 3 {
		if _, body := e.resolve(url); body["status"] != "ready" || body["stale"] != true || body["audio_url"] != want {
			t.Fatalf("stale = %v", body)
		}
	}
	jobs := e.jobs()
	if len(jobs) != 2 || jobs[0].Kind != queue.KindRevalidate || jobs[0].Priority != queue.PriorityRevalidate {
		t.Fatalf("a stale post should have exactly one revalidate job: %+v", jobs)
	}
}

func TestResolveAfterVoiceChangeRegenerates(t *testing.T) {
	e := setup(t)
	const url = "https://blog.test/post"
	_, body := e.resolve(url)
	done := e.finish(body["job_id"].(string), 3)

	fake := tts.NewFake(tts.FakeOptions{})
	voices, _ := fake.Voices(ctx)
	want, err := audio.ProfileFor(fake.Info(), voices, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	e.s.Pool = worker.NewPool(ctx, []worker.Endpoint{{URL: "fake", Engine: "kokoro", Limit: 1, Provider: fake}})
	e.s.DB.Pool.Exec(ctx, `UPDATE revisions SET voice_profile = $1 WHERE id = $2`, want.String(), done.ID)

	if _, body := e.resolve(url); body["status"] != "ready" {
		t.Fatalf("matching voice should serve ready: %v", body)
	}
	site, _ := e.s.DB.SiteByID(ctx, e.site.ID)
	site.Speed = 1.25
	if _, err := e.s.DB.UpdateSite(ctx, site); err != nil {
		t.Fatal(err)
	}
	_, body = e.resolve(url)
	if body["status"] != "preparing" || body["job_id"] == nil || body["audio_url"] != nil {
		t.Fatalf("voice change should regenerate, not serve the old voice: %v", body)
	}
	_, again := e.resolve(url)
	jobs := e.jobs()
	if again["job_id"] != body["job_id"] || len(jobs) != 2 || jobs[0].Kind != queue.KindGenerate {
		t.Fatalf("voice change jobs: %v then %v, %+v", body, again, jobs)
	}
}

func TestSiteRenderChangeMarksPostsDirty(t *testing.T) {
	e := setup(t)
	_, body := e.resolve("https://blog.test/post")
	e.finish(body["job_id"].(string), 3)
	post, _ := e.s.DB.PostByURL(ctx, e.site.ID, "https://blog.test/post")
	if post.Dirty {
		t.Fatal("fresh post is dirty")
	}
	name := "Renamed"
	if _, err := e.s.UpdateSite(ctx, e.site.ID, service.SiteInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	post, _ = e.s.DB.PostByURL(ctx, e.site.ID, "https://blog.test/post")
	if post.Dirty {
		t.Fatal("a name change marked posts dirty")
	}
	speed := 1.25
	if _, err := e.s.UpdateSite(ctx, e.site.ID, service.SiteInput{Speed: &speed}); err != nil {
		t.Fatal(err)
	}
	post, _ = e.s.DB.PostByURL(ctx, e.site.ID, "https://blog.test/post")
	if !post.Dirty {
		t.Fatal("a speed change did not mark the site's posts dirty")
	}
}

func TestResolveFailedAndQuota(t *testing.T) {
	e := setup(t)
	_, body := e.resolve("https://blog.test/broken")
	jobID := body["job_id"].(string)
	job, _ := e.s.Queue.Claim(ctx, "kokoro", "w", time.Minute)
	post, _ := e.s.DB.PostByID(ctx, e.site.ID, job.PostID)
	post.Status, post.RejectReason = store.PostRejected, "not an article: the page returned status 404"
	e.s.DB.SavePostFetch(ctx, post)
	e.s.Queue.Fail(ctx, jobID, "w", post.RejectReason)

	for _, got := range []map[string]any{second(e.call("GET", "/v1/jobs/"+jobID, "", "")), second(e.resolve("https://blog.test/broken"))} {
		if got["status"] != "failed" || !strings.Contains(got["error"].(string), "status 404") {
			t.Fatalf("failed = %v", got)
		}
	}
	e.s.DB.Pool.Exec(ctx, `UPDATE jobs SET finished_at = now() - interval '1 hour'`)
	if _, got := e.resolve("https://blog.test/broken"); got["status"] != "failed" || len(e.jobs()) != 1 {
		t.Fatalf("a rejected post inside the TTL was retried: %v", got)
	}

	e.resolve("https://blog.test/2")
	e.resolve("https://blog.test/3")
	before := len(e.jobs())
	status, got := e.resolve("https://blog.test/4")
	if status != 200 || got["status"] != "quota_exceeded" || len(e.jobs()) != before {
		t.Fatalf("over the new-post cap = %d %v", status, got)
	}

	_, got = e.resolve("https://blog.test/2")
	quotaJob, _ := e.s.Queue.Claim(ctx, "kokoro", "w", time.Minute)
	e.s.Queue.Fail(ctx, quotaJob.ID, "w", worker.QuotaExceeded+": this article needs 9000 characters")
	if _, got = e.call("GET", "/v1/jobs/"+quotaJob.ID, "", ""); got["status"] != "quota_exceeded" {
		t.Fatalf("TTS quota = %v", got)
	}
}

func second(_ int, body map[string]any) map[string]any { return body }

func TestResolveProtections(t *testing.T) {
	e := setup(t)
	if status, _ := e.call("POST", "/v1/resolve", "", `{"site_key":"pk_wrong","url":"https://blog.test/a"}`); status != http.StatusUnauthorized {
		t.Fatalf("wrong key = %d", status)
	}
	if status, _ := e.resolve("https://blog.test/a", "Origin", "https://evil.test"); status != http.StatusForbidden {
		t.Fatalf("wrong origin = %d", status)
	}
	if status, _ := e.resolve("https://elsewhere.test/a"); status != http.StatusForbidden {
		t.Fatalf("unregistered domain = %d", status)
	}
	if status, _ := e.resolve("not a url"); status != http.StatusBadRequest {
		t.Fatalf("bad URL = %d", status)
	}
	if status, _ := e.call("POST", "/v1/resolve", "", `{"site_key":`); status != http.StatusBadRequest {
		t.Fatalf("bad JSON = %d", status)
	}
	if len(e.jobs()) != 0 {
		t.Fatal("a rejected request enqueued a job")
	}

	resp := e.request("POST", "/v1/resolve", "", `{"site_key":"`+e.site.SiteKey+`","url":"https://blog.test/a"}`, "Origin", "https://blog.test")
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Access-Control-Allow-Origin") != "https://blog.test" || resp.Header.Get("X-Request-Id") == "" {
		t.Fatalf("allowed origin = %d %v", resp.StatusCode, resp.Header)
	}
	resp = e.request("OPTIONS", "/v1/resolve", "", "", "Origin", "https://blog.test", "Access-Control-Request-Method", "POST")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Content-Type") {
		t.Fatalf("preflight = %d %v", resp.StatusCode, resp.Header)
	}

	status, body := e.call("PATCH", "/admin/sites/"+e.site.ID, "admin-token", `{"status":"suspended"}`)
	if status != 200 || body["status"] != "suspended" {
		t.Fatal(status, body)
	}
	before := len(e.jobs())
	if status, _ := e.resolve("https://blog.test/b"); status != http.StatusForbidden || len(e.jobs()) != before {
		t.Fatalf("suspended site = %d", status)
	}

	limited := 0
	ipLimitPerMin = 30
	for range 2*ipLimitPerMin + 20 {
		if status, _ := e.call("GET", "/v1/jobs/nope", "", ""); status == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited < 10 {
		t.Fatalf("a flood was not rate limited (%d rejections)", limited)
	}
}

func TestAdminAndRevalidateHook(t *testing.T) {
	e := setup(t)
	for _, token := range []string{"", "wrong"} {
		if status, _ := e.call("GET", "/admin/sites", token, ""); status != http.StatusUnauthorized {
			t.Fatalf("admin with token %q = %d", token, status)
		}
	}
	bad := []string{
		`{"slug":"Bad Slug","name":"x","domains":["a.test"]}`,
		`{"slug":"x","name":"x","domains":[]}`,
		`{"slug":"x","name":"x","domains":["https://a.test/path"]}`,
		`{"slug":"x","name":"x","domains":["a.test"],"speed":9}`,
		`{"slug":"x","name":"x","domains":["a.test"],"content_selector":"p["}`,
		`{"slug":"x","name":"x","domains":["a.test"],"unknown":1}`,
	}
	for _, body := range bad {
		if status, _ := e.call("POST", "/admin/sites", "admin-token", body); status != http.StatusBadRequest {
			t.Errorf("%s = %d", body, status)
		}
	}
	if status, _ := e.call("POST", "/admin/sites", "admin-token", `{"slug":"blog","name":"again","domains":["b.test"]}`); status != http.StatusConflict {
		t.Fatalf("duplicate slug = %d", status)
	}
	if _, body := e.call("GET", "/admin/sites", "admin-token", ""); len(body["list"].([]any)) != 1 {
		t.Fatalf("sites = %v", body)
	}
	if _, body := e.call("GET", "/admin/sites/"+e.site.ID, "admin-token", ""); body["secret_hash"] != nil || body["secret"] != nil || body["site_key"] != e.site.SiteKey {
		t.Fatalf("site = %v", body)
	}
	status, body := e.call("PATCH", "/admin/sites/"+e.site.ID, "admin-token", `{"quota_chars_per_day":5000,"max_new_posts_per_day":7,"exclude_selectors":[".ad"]}`)
	if status != 200 || body["quota_chars_per_day"] != 5000.0 || body["max_new_posts_per_day"] != 7.0 || body["name"] != "Blog" {
		t.Fatal(status, body)
	}

	status, body = e.call("POST", "/admin/sites/"+e.site.ID+"/rotate-keys", "admin-token", "")
	secret, _ := body["secret"].(string)
	if status != 200 || !strings.HasPrefix(secret, "sk_") || body["site_key"] == e.site.SiteKey {
		t.Fatal(status, body)
	}
	if status, _ := e.resolve("https://blog.test/a"); status != http.StatusUnauthorized {
		t.Fatalf("the old site key still works: %d", status)
	}

	hook := "/v1/sites/" + e.site.ID + "/revalidate"
	if status, _ := e.call("POST", hook, "sk_wrong", `{"url":"https://blog.test/new"}`); status != http.StatusUnauthorized {
		t.Fatalf("hook with a wrong secret = %d", status)
	}
	status, body = e.call("POST", hook, secret, `{"url":"https://blog.test/new"}`)
	if status != http.StatusAccepted {
		t.Fatal(status, body)
	}
	_, again := e.call("POST", hook, secret, `{"url":"https://blog.test/new"}`)
	post, _ := e.s.DB.PostByID(ctx, e.site.ID, body["post_id"].(string))
	jobs := e.jobs()
	if again["job_id"] != body["job_id"] || len(jobs) != 1 || !post.Dirty || jobs[0].Priority != queue.PriorityRevalidate {
		t.Fatalf("hook: %v then %v, jobs %+v", body, again, jobs)
	}
	if _, body := e.call("GET", "/admin/sites/"+e.site.ID+"/jobs", "admin-token", ""); len(body["list"].([]any)) != 1 {
		t.Fatalf("jobs = %v", body)
	}
	if status, _ := e.call("GET", "/admin/sites/"+e.site.ID+"/revisions", "admin-token", ""); status != 200 {
		t.Fatal(status)
	}

	_, admin := routers(e.s, "")
	disabled := httptest.NewServer(admin)
	defer disabled.Close()
	resp, err := http.Get(disabled.URL + "/admin/sites")
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("admin API without ADMIN_TOKEN = %v, %v", resp, err)
	}
	resp.Body.Close()
}

func TestAudioStreaming(t *testing.T) {
	e := setup(t)
	e.blob.Put(ctx, "rev/site/a.mp3", []byte("0123456789"), "audio/mpeg")
	e.blob.Put(ctx, "private/secret.txt", []byte("no"), "text/plain")

	read := func(headers ...string) (*http.Response, string) {
		resp := e.request("GET", "/audio/rev/site/a.mp3", "", "", headers...)
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	resp, body := read()
	etag := resp.Header.Get("ETag")
	if resp.StatusCode != 200 || body != "0123456789" || etag == "" || resp.Header.Get("Accept-Ranges") != "bytes" ||
		resp.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" || resp.Header.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("full read = %d %q %v", resp.StatusCode, body, resp.Header)
	}
	resp, body = read("Range", "bytes=3-6")
	if resp.StatusCode != http.StatusPartialContent || body != "3456" || resp.Header.Get("Content-Range") != "bytes 3-6/10" {
		t.Fatalf("seek = %d %q %v", resp.StatusCode, body, resp.Header)
	}
	resp, body = read("If-None-Match", etag)
	if resp.StatusCode != http.StatusNotModified || body != "" || resp.Header.Get("Cache-Control") == "" {
		t.Fatalf("conditional = %d %q", resp.StatusCode, body)
	}
	head := e.request("HEAD", "/audio/rev/site/a.mp3", "", "")
	head.Body.Close()
	if head.StatusCode != 200 || head.ContentLength != 10 {
		t.Fatalf("HEAD = %d length %d", head.StatusCode, head.ContentLength)
	}
	for _, path := range []string{"/audio/rev/site/missing.mp3", "/audio/private/secret.txt", "/audio/rev/../private/secret.txt"} {
		if status, _ := e.call("GET", path, "", ""); status != http.StatusNotFound {
			t.Errorf("%s = %d", path, status)
		}
	}
}

func TestHealthz(t *testing.T) {
	e := setup(t)
	if status, body := e.call("GET", "/healthz", "", ""); status != 200 || len(body) != 1 || body["status"] != "ok" {
		t.Fatalf("public healthz = %d %v", status, body)
	}
	full := func() (int, map[string]any) {
		resp, err := http.Get(e.adm.URL + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out := map[string]any{}
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	status, body := full()
	if status != 200 || body["status"] != "ok" || body["database"] != "ok" || body["blob_store"] != "ok" || body["version"] != "test" {
		t.Fatalf("healthz = %d %v", status, body)
	}
	e.s.DB.Close()
	status, body = full()
	if status != 200 || body["database"] == "ok" {
		t.Fatalf("healthz with the database down = %d %v", status, body)
	}
	if status, _ := e.call("GET", "/openapi.yaml", "", ""); status != 200 {
		t.Fatal(status)
	}
	resp := e.request("GET", "/badge.js", "", "")
	js, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	etag := resp.Header.Get("ETag")
	if resp.StatusCode != 200 || !bytes.Contains(js, []byte("/v1/resolve")) || etag == "" || !strings.Contains(resp.Header.Get("Cache-Control"), "max-age") {
		t.Fatalf("badge.js = %d %v", resp.StatusCode, resp.Header)
	}
	resp = e.request("GET", "/badge.js?v=1", "", "", "If-None-Match", etag)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("badge.js with a matching ETag = %d", resp.StatusCode)
	}
}

func TestFeedAndFeedSettings(t *testing.T) {
	e := setup(t)
	_, body := e.resolve("https://blog.test/post")
	rev := e.finish(body["job_id"].(string), 3)

	fetch := func(headers ...string) (*http.Response, string) {
		resp := e.request("GET", "/feed/blog.xml", "", "", headers...)
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	resp, xml := fetch()
	for _, want := range []string{
		`<guid isPermaLink="false">` + rev.PostID + `</guid>`,
		`<enclosure url="http://audio.test/audio/rev/` + e.site.ID + `/` + rev.ID + `.mp3" length="10" type="audio/mpeg">`,
		`<itunes:duration>3</itunes:duration>`, `AI-narrated`, `<title>Hello</title>`,
		`<atom:link href="http://pod.test/feed/blog.xml" rel="self"`,
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("feed lacks %s", want)
		}
	}
	etag := resp.Header.Get("ETag")
	if resp.StatusCode != 200 || etag == "" || resp.Header.Get("Last-Modified") == "" || t.Failed() {
		t.Fatalf("feed = %d %v\n%s", resp.StatusCode, resp.Header, xml)
	}
	if again, _ := fetch(); again.Header.Get("ETag") != etag {
		t.Fatal("the feed's ETag is not stable")
	}
	if again, _ := fetch("If-Modified-Since", resp.Header.Get("Last-Modified")); again.StatusCode != http.StatusNotModified {
		t.Fatalf("feed with If-Modified-Since = %d", again.StatusCode)
	}
	head := e.request("HEAD", "/feed/blog.xml", "", "")
	head.Body.Close()
	if head.StatusCode != 200 || head.Header.Get("ETag") != etag {
		t.Fatalf("HEAD feed = %d %v", head.StatusCode, head.Header)
	}

	post := "/admin/sites/" + e.site.ID + "/posts/" + rev.PostID
	if status, _ := e.call("PATCH", post, "admin-token", `{}`); status != http.StatusBadRequest {
		t.Fatalf("patch without in_feed = %d", status)
	}
	if status, body := e.call("PATCH", post, "admin-token", `{"in_feed":false}`); status != 200 || body["in_feed"] != false {
		t.Fatal(status, body)
	}
	if resp, xml := fetch(); strings.Contains(xml, "<item>") || resp.Header.Get("ETag") == etag {
		t.Fatalf("a post taken out of the feed is still listed:\n%s", xml)
	}
	if status, _ := e.call("GET", "/feed/missing.xml", "", ""); status != http.StatusNotFound {
		t.Fatalf("unknown feed = %d", status)
	}

	images := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		side := 1400
		if r.URL.Path == "/small.png" {
			side = 300
		}
		png.Encode(w, image.NewGray(image.Rect(0, 0, side, side)))
	}))
	defer images.Close()
	site := "/admin/sites/" + e.site.ID
	rejected := []string{
		`{"feed_image_url":"` + images.URL + `/small.png"}`,
		`{"feed_owner_email":"not an email"}`,
		`{"feed_category":"Tech"}`,
		`{"feed_category":"Arts > Tech News"}`,
		`{"feed_language":"English"}`,
		`{"feed_new_url":"ftp://elsewhere.test/feed.xml"}`,
		`{"feed_image_url":"` + images.URL + `/cover.gif"}`,
		`{"sitemap_url":"https://elsewhere.test/sitemap.xml"}`,
	}
	for _, body := range rejected {
		if status, _ := e.call("PATCH", site, "admin-token", body); status != http.StatusBadRequest {
			t.Errorf("%s = %d", body, status)
		}
	}
	status, body := e.call("PATCH", site, "admin-token", `{"feed_image_url":"`+images.URL+`/cover.png","feed_owner_email":"a@blog.test",
		"feed_title":"Blog Radio","feed_category":"News > Tech News","feed_explicit":true,"feed_language":"en-us","sitemap_url":"https://blog.test/sitemap.xml"}`)
	if status != 200 || body["feed_title"] != "Blog Radio" {
		t.Fatal(status, body)
	}
	_, xml = fetch()
	for _, want := range []string{`<title>Blog Radio</title>`, `<itunes:category text="News">`, `<itunes:category text="Tech News">`, `<language>en-us</language>`, `<itunes:explicit>true</itunes:explicit>`,
		`<itunes:email>a@blog.test</itunes:email>`, `<itunes:image href="` + images.URL + `/cover.png">`} {
		if !strings.Contains(xml, want) {
			t.Errorf("feed lacks %s:\n%s", want, xml)
		}
	}
}

func TestArtworkUpload(t *testing.T) {
	e := setup(t)
	encode := func(side int) string {
		var buf bytes.Buffer
		png.Encode(&buf, image.NewGray(image.Rect(0, 0, side, side)))
		return buf.String()
	}
	path := "/admin/sites/" + e.site.ID + "/artwork"
	if status, _ := e.call("PUT", path, "admin-token", encode(300)); status != http.StatusBadRequest {
		t.Fatalf("small artwork = %d", status)
	}
	if status, _ := e.call("PUT", path, "admin-token", "not an image"); status != http.StatusBadRequest {
		t.Fatalf("non-image = %d", status)
	}
	if status, _ := e.call("PUT", path, "admin-token", strings.Repeat("x", maxArtwork+1)); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized artwork = %d", status)
	}
	status, body := e.call("PUT", path, "admin-token", encode(1400))
	art, _ := body["feed_image_url"].(string)
	prefix := "http://audio.test/audio/art/" + e.site.ID + "/"
	if status != 200 || !strings.HasPrefix(art, prefix) || !strings.HasSuffix(art, ".png") {
		t.Fatal(status, body)
	}
	resp := e.request("GET", "/audio/"+strings.TrimPrefix(art, "http://audio.test/audio/"), "", "")
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("artwork served as %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if status, _ := e.call("PATCH", "/admin/sites/"+e.site.ID, "admin-token", `{"feed_title":"Still saves"}`); status != 200 {
		t.Fatalf("saving with uploaded artwork = %d", status)
	}
}
