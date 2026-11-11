package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

var ctx = context.Background()

type env struct {
	t    *testing.T
	s    *Server
	srv  *httptest.Server
	site store.Site
	blob *store.Mem
}

func setup(t *testing.T) *env {
	db, _ := storetest.Open(t)
	q := queue.New(db.Pool)
	blobs := store.NewMem()
	s := &Server{
		DB: db, Queue: q, Blobs: blobs, Submit: &worker.Submitter{DB: db, Queue: q, DefaultCap: 3},
		Cfg: Config{AudioBaseURL: "http://audio.test/audio", PlaybackMode: "auto", RevalidateTTL: time.Hour, AdminToken: "admin-token", Version: "test"},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	e := &env{t: t, s: s, srv: httptest.NewServer(s.Handler()), blob: blobs}
	t.Cleanup(e.srv.Close)
	status, body := e.call("POST", "/admin/sites", "admin-token", `{"slug":"blog","name":"Blog","domains":["blog.test"],"engine":"kokoro"}`)
	if status != http.StatusCreated {
		t.Fatal(status, body)
	}
	e.site, _ = db.SiteBySlug(ctx, "blog")
	return e
}

func (e *env) request(method, path, token, body string, headers ...string) *http.Response {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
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
		if _, body := e.resolve(url); body["status"] != "ready" || body["audio_url"] != want || body["stale"] != nil || body["title"] != "Hello" {
			t.Fatalf("ready = %v", body)
		}
	}
	if len(e.jobs()) != 1 {
		t.Fatalf("resolving a fresh ready post enqueued work: %d jobs", len(e.jobs()))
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

	e.s.Cfg.AdminToken = ""
	if status, _ := e.call("GET", "/admin/sites", "", ""); status != http.StatusNotFound {
		t.Fatalf("admin API without ADMIN_TOKEN = %d", status)
	}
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
	status, body := e.call("GET", "/healthz", "", "")
	if status != 200 || body["status"] != "ok" || body["database"] != "ok" || body["blob_store"] != "ok" || body["version"] != "test" {
		t.Fatalf("healthz = %d %v", status, body)
	}
	e.s.DB.Close()
	status, body = e.call("GET", "/healthz", "", "")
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
