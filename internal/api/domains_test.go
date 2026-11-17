package api

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SwastikGorai/PagePlayer/internal/store"
)

func (e *env) verifyAll(siteID string) {
	e.t.Helper()
	if _, err := e.s.DB.Pool.Exec(ctx, `UPDATE sites SET domains = pending_domains, pending_domains = '{}' WHERE id = $1`, siteID); err != nil {
		e.t.Fatal(err)
	}
}

type pages struct {
	mu   sync.Mutex
	body string
	srv  *httptest.Server
}

func newPages(t *testing.T) *pages {
	p := &pages{}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			http.Redirect(w, r, strings.Replace(p.srv.URL, "127.0.0.1", "localhost", 1)+"/page", http.StatusFound)
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<html><body>"+p.body+"</body></html>")
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *pages) set(body string) {
	p.mu.Lock()
	p.body = body
	p.mu.Unlock()
}

func badgeTag(key string) string {
	return `<script async src="/badge.js" data-site-key="` + key + `"></script>`
}

func stringsOf(v any) []string {
	out := []string{}
	for _, s := range v.([]any) {
		out = append(out, s.(string))
	}
	return out
}

func TestDomainVerification(t *testing.T) {
	e := setup(t)
	p := newPages(t)
	a, b := e.signup("a@example.com"), e.signup("b@example.com")

	status, site := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["127.0.0.1"]}`)
	if status != 201 || len(stringsOf(site["domains"])) != 0 || stringsOf(site["pending_domains"])[0] != "127.0.0.1" {
		t.Fatalf("create = %d %v", status, site)
	}
	id, key := site["id"].(string), site["site_key"].(string)
	page := p.srv.URL + "/page"
	resolve := func(headers ...string) (int, map[string]any) {
		return e.call("POST", "/v1/resolve", "", `{"site_key":"`+key+`","url":"`+page+`"}`, headers...)
	}
	verify := func(cookie, siteID, url string) (int, map[string]any) {
		return e.as(cookie, "POST", "/v1/me/sites/"+siteID+"/verify-domain", `{"url":"`+url+`"}`)
	}

	for _, headers := range [][]string{nil, {"Origin", p.srv.URL}} {
		if status, body := resolve(headers...); status != 403 || !strings.Contains(body["error"].(string), "not verified") {
			t.Fatalf("resolve on an unverified domain = %d %v", status, body)
		}
	}
	if len(e.jobs()) != 0 {
		t.Fatal("an unverified domain got a job")
	}

	_, other := e.as(b, "POST", "/v1/me/sites", `{"slug":"b-blog","name":"B","domains":["127.0.0.1"]}`)
	rejected := map[string]string{
		"no badge":           "<p>nothing here</p>",
		"key as plain text":  "<p>" + key + "</p><p>data-site-key=\"" + key + "\"</p>",
		"another site's key": badgeTag(other["site_key"].(string)),
	}
	for name, body := range rejected {
		p.set(body)
		if status, out := verify(a, id, page); status != 400 {
			t.Fatalf("%s = %d %v", name, status, out)
		}
	}
	p.set(badgeTag(key))
	if status, out := verify(a, id, "https://unclaimed.example/page"); status != 400 {
		t.Fatalf("a URL outside the pending domains = %d %v", status, out)
	}
	if status, out := verify(a, id, p.srv.URL+"/elsewhere"); status != 400 {
		t.Fatalf("a redirect to another host = %d %v", status, out)
	}
	if status, out := verify(b, id, page); status != 404 {
		t.Fatalf("another account verified the site: %d %v", status, out)
	}

	status, verified := verify(a, id, page)
	if status != 200 || stringsOf(verified["domains"])[0] != "127.0.0.1" || len(stringsOf(verified["pending_domains"])) != 0 {
		t.Fatalf("verify = %d %v", status, verified)
	}
	if status, body := resolve("Origin", p.srv.URL); status != 200 || body["status"] != "preparing" {
		t.Fatalf("resolve after verification = %d %v", status, body)
	}

	p.set(badgeTag(other["site_key"].(string)))
	if status, out := verify(b, other["id"].(string), page); status != 409 {
		t.Fatalf("a domain verified elsewhere = %d %v", status, out)
	}

	patch := func(domains string) map[string]any {
		t.Helper()
		status, out := e.as(a, "PATCH", "/v1/me/sites/"+id, `{"domains":`+domains+`,"status":"suspended","quota_chars_per_day":9}`)
		if status != 200 || out["status"] != "active" || out["quota_chars_per_day"] != 0.0 {
			t.Fatalf("patch %s = %d %v", domains, status, out)
		}
		return out
	}
	out := patch(`["127.0.0.1","New.Test"]`)
	if d, pending := stringsOf(out["domains"]), stringsOf(out["pending_domains"]); len(d) != 1 || d[0] != "127.0.0.1" || len(pending) != 1 || pending[0] != "new.test" {
		t.Fatalf("adding a domain = %v", out)
	}
	patch(`["new.test"]`)
	out = patch(`["127.0.0.1","new.test"]`)
	if len(stringsOf(out["domains"])) != 0 || len(stringsOf(out["pending_domains"])) != 2 {
		t.Fatalf("a removed domain came back verified: %v", out)
	}
	if status, body := resolve(); status != 403 {
		t.Fatalf("resolve after removing the domain = %d %v", status, body)
	}
	if status, body := e.as(a, "PATCH", "/v1/me/sites/"+id, `{"domains":[]}`); status != 400 {
		t.Fatalf("a site with no domain = %d %v", status, body)
	}
	if status, body := e.as(b, "PATCH", "/v1/me/sites/"+id, `{"name":"Taken"}`); status != 404 {
		t.Fatalf("another account patched the site: %d %v", status, body)
	}
}

func TestDeleteSiteAndAccount(t *testing.T) {
	e := setup(t)
	a, b := e.signup("a@example.com"), e.signup("b@example.com")
	_, site := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["a.test"]}`)
	id := site["id"].(string)
	e.verifyAll(id)

	segKey, revKey := "seg/"+id+"/vp/c0.mp3", "rev/"+id+"/r0.mp3"
	e.blob.Put(ctx, segKey, []byte("segment"), "audio/mpeg")
	e.blob.Put(ctx, revKey, []byte("revision"), "audio/mpeg")
	e.s.DB.PutSegment(ctx, store.Segment{SiteID: id, VoiceProfile: "vp", ChunkHash: "c0", BlobKey: segKey, Bytes: 7}, 10)
	post, _, _ := e.s.DB.FindOrCreatePost(ctx, id, "https://a.test/post", 10)
	rev, _ := e.s.DB.FindOrCreateRevision(ctx, id, post.ID, "hash", "vp")
	if err := e.s.DB.Promote(ctx, id, post.ID, rev.ID, revKey, 8, 1000); err != nil {
		t.Fatal(err)
	}
	gone := func(key string) bool {
		_, err := e.blob.Head(ctx, key)
		return errors.Is(err, store.ErrNotFound)
	}

	if status, _ := e.as(b, "DELETE", "/v1/me/sites/"+id, ""); status != 404 || gone(segKey) {
		t.Fatalf("another account deleted the site: %d", status)
	}
	if status, body := e.as(a, "DELETE", "/v1/me/sites/"+id, ""); status != 200 {
		t.Fatalf("delete = %d %v", status, body)
	}
	if !gone(segKey) || !gone(revKey) {
		t.Fatal("blobs were left behind")
	}
	if status, _ := e.as(a, "GET", "/v1/me/sites/"+id, ""); status != 404 {
		t.Fatalf("deleted site = %d", status)
	}
	if _, me := e.as(a, "GET", "/v1/me", ""); me["chars_this_month"] != 10.0 || me["site_count"] != 0.0 {
		t.Fatalf("usage after deleting the site = %v", me)
	}

	_, second := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-two","name":"A2","domains":["a2.test"]}`)
	if status, body := e.as(a, "DELETE", "/v1/me", `{"password":"not the password"}`); status != 400 {
		t.Fatalf("delete account with a wrong password = %d %v", status, body)
	}
	if status, body := e.as(a, "DELETE", "/v1/me", `{"password":"`+testPassword+`"}`); status != 200 {
		t.Fatalf("delete account = %d %v", status, body)
	}
	if status, _ := e.call("POST", "/v1/auth/login", "", credentials("a@example.com", testPassword)); status != 401 {
		t.Fatalf("login after deletion = %d", status)
	}
	if status, _ := e.admin("GET", "/admin/sites/"+second["id"].(string), ""); status != 404 {
		t.Fatalf("the deleted account's site = %d", status)
	}

	_, bSite := e.as(b, "POST", "/v1/me/sites", `{"slug":"b-blog","name":"B","domains":["b.test"]}`)
	_, accounts := e.admin("GET", "/admin/accounts", "")
	bID := accounts["list"].([]any)[0].(map[string]any)["id"].(string)
	if status, body := e.admin("DELETE", "/admin/accounts/"+bID, ""); status != 200 {
		t.Fatalf("admin delete account = %d %v", status, body)
	}
	if status, _ := e.admin("GET", "/admin/sites/"+bSite["id"].(string), ""); status != 404 {
		t.Fatalf("the site of an account the admin deleted = %d", status)
	}
	if status, _ := e.admin("DELETE", "/admin/sites/"+e.site.ID, ""); status != 200 {
		t.Fatalf("admin delete site = %d", status)
	}
	if status, _ := e.admin("DELETE", "/admin/sites/"+e.site.ID, ""); status != 404 {
		t.Fatalf("deleting a site twice = %d", status)
	}
}
