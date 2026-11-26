package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SwastikGorai/PagePlayer/web/picker"
)

func TestPreview(t *testing.T) {
	e := setup(t)
	var mu sync.Mutex
	fetches := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		fetches[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<html><head><title>Stub</title></head><body><article>`+
			`<p>`+strings.Repeat("word ", 80)+`</p><p>`+strings.Repeat("more ", 80)+`</p>`+
			`<p class="ad">junk</p></article></body></html>`)
	}))
	defer srv.Close()

	a, b := e.signup("a@example.com"), e.signup("b@example.com")
	_, site := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["127.0.0.1"]}`)
	id := site["id"].(string)
	e.verifyAll(id)
	page := srv.URL + "/post"
	preview := func(cookie, body string) (int, map[string]any) {
		return e.as(cookie, "POST", "/v1/me/sites/"+id+"/preview", body)
	}

	status, res := preview(a, `{"url":"`+page+`","content_selector":"p","exclude_selectors":[".ad"],"candidates":["p","p[","h1"]}`)
	if status != 200 || res["mode"] != "selector" || res["title"] != "Stub" || res["url"] != page ||
		res["final_url"] != page || res["paragraphs"] != 3.0 || res["words"] != 161.0 ||
		res["matches"] != 2.0 || res["min_words"] != 150.0 || res["chars"] == nil || res["problem"] != nil {
		t.Fatalf("preview = %d %v", status, res)
	}
	if first := res["first"].([]any); len(first) != 3 || first[0] != "Stub" {
		t.Fatalf("first = %v", first)
	}
	candidates := res["candidates"].([]any)
	if len(candidates) != 3 ||
		candidates[0].(map[string]any)["valid"] != true || candidates[0].(map[string]any)["matches"] != 2.0 ||
		candidates[1].(map[string]any)["valid"] != false || candidates[1].(map[string]any)["problem"] == nil ||
		candidates[2].(map[string]any)["matches"] != 0.0 {
		t.Fatalf("candidates = %v", candidates)
	}

	if status, res = preview(a, `{"url":"`+page+`"}`); status != 200 || res["mode"] != "auto" || res["matches"] != 0.0 {
		t.Fatalf("preview without a selector = %d %v", status, res)
	}
	mu.Lock()
	hits := fetches["/post"]
	mu.Unlock()
	if hits != 1 {
		t.Fatalf("the stub page was fetched %d times, want once", hits)
	}

	if _, pending := e.as(b, "POST", "/v1/me/sites", `{"slug":"b-blog","name":"B","domains":["b.test"]}`); true {
		if status, body := e.as(b, "POST", "/v1/me/sites/"+pending["id"].(string)+"/preview", `{"url":"`+page+`"}`); status != 400 ||
			body["error"] != "127.0.0.1 is not a verified domain of this site" {
			t.Fatalf("a pending domain = %d %v", status, body)
		}
	}
	if status, body := e.call("POST", "/admin/sites/"+e.site.ID+"/preview", "admin-token", `{"url":"`+page+`"}`); status != 400 ||
		body["error"] != "127.0.0.1 is not a verified domain of this site" {
		t.Fatalf("another site's domain = %d %v", status, body)
	}
	if status, _ := preview(a, `{"url":"`+page+`","content_selector":"p["}`); status != 400 {
		t.Fatalf("an invalid selector = %d", status)
	}
	if status, _ := preview(a, `{"url":"`+page+`","candidates":["p","p","p","p","p","p","p","p","p"]}`); status != 400 {
		t.Fatalf("nine candidates = %d", status)
	}
	if status, _ := e.call("POST", "/v1/me/sites/"+id+"/preview", "", `{"url":"`+page+`"}`); status != http.StatusUnauthorized {
		t.Fatalf("signed out = %d", status)
	}
	if status, _ := e.call("GET", "/v1/me/sites/"+id+"/preview/document?url="+page, "", ""); status != http.StatusUnauthorized {
		t.Fatalf("document signed out = %d", status)
	}
	if status, _ := e.as(b, "POST", "/v1/me/sites/"+id+"/preview", `{"url":"`+page+`"}`); status != http.StatusNotFound {
		t.Fatalf("another account's site = %d", status)
	}

	// The document is fetched in-process, straight through the router with no
	// TCP, so the assertions cover exactly what our server writes: content
	// filtering software such as AdGuard injects script tags into plain-HTTP
	// responses on the loopback.
	rec := httptest.NewRecorder()
	docReq, err := http.NewRequest("GET", "/v1/me/sites/"+id+"/preview/document?url="+page, nil)
	if err != nil {
		t.Fatal(err)
	}
	docReq.Header.Set("Cookie", a)
	e.srv.Config.Handler.ServeHTTP(rec, docReq)
	resp := rec.Result()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	doc := string(raw)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("document = %d:\n%.400s", resp.StatusCode, doc)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	for _, want := range []string{"sandbox allow-scripts", `script-src '` + picker.Hash + `'`, "frame-ancestors 'self'", "base-uri " + srv.URL} {
		if !strings.Contains(csp, want) {
			t.Errorf("the CSP lacks %q: %s", want, csp)
		}
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" ||
		resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("document headers = %v", resp.Header)
	}
	if n := strings.Count(doc, "<script"); n != 1 || !strings.Contains(doc, "pp-ready") || !strings.Contains(doc, "pp-set") {
		t.Errorf("%d script tags in the document:\n%.400s", n, doc)
	}

	_, adminSite := e.call("POST", "/admin/sites", "admin-token", `{"slug":"preview-admin","name":"P","domains":["127.0.0.1"]}`)
	if status, res = e.call("POST", "/admin/sites/"+adminSite["id"].(string)+"/preview", "admin-token", `{"url":"`+srv.URL+`/other"}`); status != 200 || res["words"] == nil {
		t.Fatalf("admin preview = %d %v", status, res)
	}
	mu.Lock()
	defer mu.Unlock()
	if fetches["/other"] != 1 {
		t.Fatalf("fetches = %v", fetches)
	}
}
