package api

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCustomerSiteRoutesAreOwnerOnly(t *testing.T) {
	e := setup(t)
	a, b := e.signup("a@example.com"), e.signup("b@example.com")
	_, site := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["a.test"]}`)
	id := site["id"].(string)
	e.verifyAll(id)
	e.call("POST", "/v1/resolve", "", `{"site_key":"`+site["site_key"].(string)+`","url":"https://a.test/post"}`)

	_, posts := e.as(a, "GET", "/v1/me/sites/"+id+"/posts", "")
	if len(posts["list"].([]any)) != 1 {
		t.Fatalf("posts = %v", posts)
	}
	post := posts["list"].([]any)[0].(map[string]any)["id"].(string)

	routes := []struct{ method, path, body string }{
		{"GET", "", ""},
		{"PATCH", "", `{"name":"Taken"}`},
		{"DELETE", "", ""},
		{"POST", "/verify-domain", `{"url":"https://a.test/"}`},
		{"POST", "/rotate-keys", ""},
		{"GET", "/jobs", ""},
		{"GET", "/posts", ""},
		{"PATCH", "/posts/" + post, `{"in_feed":false}`},
		{"POST", "/prewarm", ""},
	}
	for _, r := range routes {
		if status, body := e.as(b, r.method, "/v1/me/sites/"+id+r.path, r.body); status != 404 {
			t.Errorf("%s %s as another account = %d %v", r.method, r.path, status, body)
		}
		if status, _ := e.call(r.method, "/v1/me/sites/"+id+r.path, "", r.body); status != 401 {
			t.Errorf("%s %s signed out = %d", r.method, r.path, status)
		}
	}

	if status, jobs := e.as(a, "GET", "/v1/me/sites/"+id+"/jobs", ""); status != 200 || len(jobs["list"].([]any)) != 1 {
		t.Fatalf("jobs = %d %v", status, jobs)
	}
	if status, body := e.as(a, "PATCH", "/v1/me/sites/"+id+"/posts/"+post, `{"in_feed":false}`); status != 200 || body["in_feed"] != false {
		t.Fatalf("post patch = %d %v", status, body)
	}
	status, rotated := e.as(a, "POST", "/v1/me/sites/"+id+"/rotate-keys", "")
	if status != 200 || rotated["secret"] == nil || rotated["site_key"] == site["site_key"] {
		t.Fatalf("rotate = %d %v", status, rotated)
	}
	if status, body := e.as(a, "POST", "/v1/me/sites/"+id+"/prewarm", ""); status != 400 {
		t.Fatalf("prewarm without a sitemap = %d %v", status, body)
	}
	if status, _ := e.as(a, "POST", "/v1/me/sites/"+id+"/prewarm", ""); status != 429 {
		t.Fatalf("second prewarm in a minute = %d", status)
	}
}

func TestRevalidateFromDashboard(t *testing.T) {
	e := setup(t)
	a, b := e.signup("a@example.com"), e.signup("b@example.com")
	_, site := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["a.test"]}`)
	id := site["id"].(string)
	e.verifyAll(id)
	e.call("POST", "/v1/resolve", "", `{"site_key":"`+site["site_key"].(string)+`","url":"https://a.test/post"}`)

	body := `{"url":"https://a.test/post"}`
	if status, _ := e.as(b, "POST", "/v1/me/sites/"+id+"/revalidate", body); status != 404 {
		t.Fatalf("revalidate as another account = %d, want 404", status)
	}
	if status, _ := e.call("POST", "/v1/me/sites/"+id+"/revalidate", "", body); status != 401 {
		t.Fatalf("revalidate signed out = %d, want 401", status)
	}
	status, queued := e.as(a, "POST", "/v1/me/sites/"+id+"/revalidate", body)
	if status != 202 || queued["job_id"] == nil {
		t.Fatalf("owner revalidate = %d %v, want 202 + job_id", status, queued)
	}
	post, err := e.s.DB.PostByURL(ctx, id, "https://a.test/post")
	if err != nil || !post.Dirty {
		t.Fatalf("post after dashboard revalidate = %+v, %v", post, err)
	}
	_, again := e.call("POST", "/admin/sites/"+id+"/revalidate", "admin-token", body)
	if again["job_id"] != queued["job_id"] {
		t.Fatalf("admin revalidate = %v, want the shared job %v", again, queued)
	}
	if status, _ := e.call("POST", "/admin/sites/"+id+"/revalidate", "wrong", body); status != 401 {
		t.Fatalf("admin revalidate with a wrong token = %d, want 401", status)
	}
}

func TestPasswordChangeEndsOtherSessions(t *testing.T) {
	e := setup(t)
	first := e.signup("a@example.com")
	second, _ := sessionOf(t, e.request("POST", "/v1/auth/login", "", credentials("a@example.com", testPassword)))
	const replacement = "a brand new password"

	if status, body := e.as(first, "PATCH", "/v1/me", `{"current_password":"wrong","new_password":"`+replacement+`"}`); status != 400 {
		t.Fatalf("wrong current password = %d %v", status, body)
	}
	if status, body := e.as(first, "PATCH", "/v1/me", `{"current_password":"`+testPassword+`","new_password":"short"}`); status != 400 {
		t.Fatalf("short new password = %d %v", status, body)
	}
	if status, body := e.as(first, "PATCH", "/v1/me", `{"current_password":"`+testPassword+`","new_password":"`+replacement+`"}`); status != 200 {
		t.Fatalf("change = %d %v", status, body)
	}
	if status, _ := e.as(first, "GET", "/v1/me", ""); status != 200 {
		t.Fatalf("the session that changed the password = %d", status)
	}
	if status, _ := e.as(second, "GET", "/v1/me", ""); status != 401 {
		t.Fatalf("another session after the change = %d", status)
	}
	if status, _ := e.call("POST", "/v1/auth/login", "", credentials("a@example.com", testPassword)); status != 401 {
		t.Fatalf("login with the old password = %d", status)
	}
	if status, _ := e.call("POST", "/v1/auth/login", "", credentials("a@example.com", replacement)); status != 200 {
		t.Fatalf("login with the new password = %d", status)
	}
}

func TestOperatorOverviewAndFilters(t *testing.T) {
	e := setup(t)
	e.s.Cfg.SignupMode = "approval"
	a := e.signup("alice@example.com")
	e.signup("bob@example.org")
	_, accounts := e.admin("GET", "/admin/accounts?q=ALICE", "")
	if list := accounts["list"].([]any); len(list) != 1 || list[0].(map[string]any)["email"] != "alice@example.com" {
		t.Fatalf("email search = %v", accounts)
	}
	id := accounts["list"].([]any)[0].(map[string]any)["id"].(string)
	e.admin("PATCH", "/admin/accounts/"+id, `{"status":"active"}`)
	_, site := e.as(a, "POST", "/v1/me/sites", `{"slug":"a-blog","name":"A","domains":["a.test"]}`)
	e.verifyAll(site["id"].(string))
	e.resolve("https://blog.test/post")

	status, o := e.admin("GET", "/admin/overview", "")
	counts := o["accounts"].(map[string]any)
	jobs := o["jobs"].([]any)
	if status != 200 || o["signup_mode"] != "approval" || counts["active"] != 1.0 || counts["pending"] != 1.0 || counts["suspended"] != 0.0 ||
		o["sites"] != 2.0 || len(jobs) != 1 || jobs[0].(map[string]any)["status"] != "queued" || jobs[0].(map[string]any)["count"] != 1.0 {
		t.Fatalf("overview = %d %v", status, o)
	}
	if status, _ := e.call("GET", "/admin/overview", "", ""); status != 401 {
		t.Fatalf("overview without the token = %d", status)
	}

	_, all := e.admin("GET", "/admin/sites", "")
	_, mine := e.admin("GET", "/admin/sites?account="+id, "")
	_, none := e.admin("GET", "/admin/sites?account=not-an-id", "")
	owned := mine["list"].([]any)
	if len(all["list"].([]any)) != 2 || len(owned) != 1 || owned[0].(map[string]any)["account_email"] != "alice@example.com" || len(none["list"].([]any)) != 0 {
		t.Fatalf("site filter: all %v, mine %v, none %v", all, mine, none)
	}
	if status, engines := e.admin("GET", "/admin/engines", ""); status != 200 || engines["list"] == nil {
		t.Fatalf("engines = %d %v", status, engines)
	}
	if status, posts := e.admin("GET", "/admin/sites/"+e.site.ID+"/posts", ""); status != 200 || len(posts["list"].([]any)) != 1 {
		t.Fatalf("admin posts = %d %v", status, posts)
	}
}

func TestPagesAreServedWithoutATokenButDataIsNot(t *testing.T) {
	public, admin := newPlainServer(t)
	pages := map[string]string{
		"/":                                    `href="app/"`,
		"/assets/landing.js":                   "assets/audio/hero.mp3",
		"/demo/":                               `src="../assets/demo.js"`,
		"/badge/":                              "badge-spec.js",
		"/app/":                                `src="app.js"`,
		"/app/app.js":                          "/v1/me",
		"/ui/ui.js":                            "export function client",
		"/ui/motion.js":                        "export function fadeSwap",
		"/ui/settings.js":                      "export const SETTINGS",
		"/ui/docs.js":                          "export function docs",
		"/ui/selector.js":                      "export function candidates",
		"/ui/site.js":                          "export function siteView",
		"/ui/ui.css":                           ".setting-row",
		"/ui/foundation/tokens.css":            "--paper",
		"/ui/foundation/components.css":        ".btn",
		"/ui/site.css":                         ".tab-indicator",
		"/ui/content.css":                      ".preview-grid",
		"/ui/views.css":                        ".verify",
		"/ui/docs.css":                         ".doc-row",
		"/ui/fonts/AlloVariableFriendly.woff2": "wOF2",
		"/ui/fonts/GeistMono-Variable.woff2":   "wOF2",
		"/tokens.css":                          "--paper",
		"admin /console/":                      `src="console.js"`,
		"admin /console/console.js":            "sessionStorage",
		"admin /ui/ui.js":                      "export function client",
		"admin /ui/site.js":                    "export function siteView",
		"admin /ui/ui.css":                     ".setting-row",
		"admin /tokens.css":                    "--paper",
	}
	for path, want := range pages {
		url := public + path
		if rest, ok := strings.CutPrefix(path, "admin "); ok {
			url = admin + rest
		}
		resp, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Errorf("%s = %d, missing %q", path, resp.StatusCode, want)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("%s has Content-Security-Policy %q", path, csp)
		}
	}
	for _, path := range []string{"/admin/overview", "/console/"} {
		resp, err := http.Get(public + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s on the public port = %d", path, resp.StatusCode)
		}
	}
	resp, _ := http.Get(admin + "/admin/overview")
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("admin data with no ADMIN_TOKEN configured = %d", resp.StatusCode)
	}
}

func TestUnknownPageGetsTheNotFoundPageOnlyInABrowser(t *testing.T) {
	public, _ := newPlainServer(t)
	get := func(accept string) (int, string) {
		req, _ := http.NewRequest("GET", public+"/no/such/page", nil)
		req.Header.Set("Accept", accept)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if status, body := get("text/html,*/*"); status != 404 || !strings.Contains(body, "This page was never recorded") {
		t.Errorf("browser = %d %q", status, body)
	}
	if status, body := get("application/json"); status != 404 || strings.Contains(body, "<html") {
		t.Errorf("api client = %d %q", status, body)
	}
}
