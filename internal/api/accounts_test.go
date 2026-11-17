package api

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testPassword = "correct horse battery"

func credentials(email, password string) string {
	return `{"email":"` + email + `","password":"` + password + `"}`
}

func sessionOf(t *testing.T, resp *http.Response) (string, *http.Cookie) {
	t.Helper()
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookie {
			return c.Name + "=" + c.Value, c
		}
	}
	body, _ := io.ReadAll(resp.Body)
	t.Fatalf("no session cookie: %d %s", resp.StatusCode, body)
	return "", nil
}

func (e *env) signup(email string) string {
	e.t.Helper()
	cookie, _ := sessionOf(e.t, e.request("POST", "/v1/auth/signup", "", credentials(email, testPassword)))
	return cookie
}

func (e *env) as(cookie, method, path, body string, headers ...string) (int, map[string]any) {
	e.t.Helper()
	return e.call(method, path, "", body, append(headers, "Cookie", cookie)...)
}

func TestSignupModes(t *testing.T) {
	e := setup(t)

	e.s.Cfg.SignupMode = ""
	if status, body := e.call("POST", "/v1/auth/signup", "", credentials("a@example.com", testPassword)); status != 403 {
		t.Fatalf("closed signup = %d %v", status, body)
	}

	e.s.Cfg.SignupMode = "approval"
	resp := e.request("POST", "/v1/auth/signup", "", credentials("A@Example.com ", testPassword))
	if resp.StatusCode != 201 {
		t.Fatalf("approval signup = %d", resp.StatusCode)
	}
	cookie, _ := sessionOf(t, resp)
	if status, body := e.as(cookie, "GET", "/v1/me", ""); status != 200 || body["status"] != "pending" || body["email"] != "a@example.com" || body["password_hash"] != nil {
		t.Fatalf("pending account = %d %v", status, body)
	}
	if status, body := e.as(cookie, "POST", "/v1/me/sites", `{"slug":"mine","name":"Mine","domains":["mine.test"]}`); status != 403 {
		t.Fatalf("pending account created a site: %d %v", status, body)
	}
}

func TestSignupValidation(t *testing.T) {
	e := setup(t)
	e.signup("a@example.com")
	cases := map[string]struct {
		body string
		want int
	}{
		"duplicate email":   {credentials("a@example.com", testPassword), 409},
		"short password":    {credentials("b@example.com", "too short"), 400},
		"overlong password": {credentials("b@example.com", strings.Repeat("x", 73)), 400},
		"not an email":      {credentials("Bob <b@example.com>", testPassword), 400},
	}
	for name, c := range cases {
		if status, body := e.call("POST", "/v1/auth/signup", "", c.body); status != c.want {
			t.Errorf("%s = %d %v, want %d", name, status, body, c.want)
		}
	}
}

func TestLoginAndSession(t *testing.T) {
	e := setup(t)
	e.signup("a@example.com")

	unknownStatus, unknown := e.call("POST", "/v1/auth/login", "", credentials("nobody@example.com", testPassword))
	wrongStatus, wrong := e.call("POST", "/v1/auth/login", "", credentials("a@example.com", "not the password"))
	if unknownStatus != 401 || wrongStatus != 401 || unknown["error"] != wrong["error"] {
		t.Fatalf("unknown email = %d %v, wrong password = %d %v", unknownStatus, unknown, wrongStatus, wrong)
	}

	cookie, raw := sessionOf(t, e.request("POST", "/v1/auth/login", "", credentials("a@example.com", testPassword)))
	if !raw.HttpOnly || raw.SameSite != http.SameSiteLaxMode || raw.Secure || raw.MaxAge != 3600 {
		t.Fatalf("cookie = %+v", raw)
	}
	if status, _ := e.as(cookie, "GET", "/v1/me", ""); status != 200 {
		t.Fatalf("me = %d", status)
	}
	if status, _ := e.call("GET", "/v1/me", "", ""); status != 401 {
		t.Fatalf("me without a cookie = %d", status)
	}
	if status, _ := e.as(cookie, "POST", "/v1/auth/logout", ""); status != 200 {
		t.Fatalf("logout = %d", status)
	}
	if status, _ := e.as(cookie, "GET", "/v1/me", ""); status != 401 {
		t.Fatalf("me after logout = %d", status)
	}

	e.s.Cfg.SessionTTL = -time.Hour
	expired, _ := sessionOf(t, e.request("POST", "/v1/auth/login", "", credentials("a@example.com", testPassword)))
	if status, _ := e.as(expired, "GET", "/v1/me", ""); status != 401 {
		t.Fatalf("me with an expired session = %d", status)
	}
	if err := e.s.DB.DeleteExpiredSessions(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	e.s.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&left)
	if left != 1 {
		t.Fatalf("%d sessions left, want only the signup session", left)
	}
}

func TestCustomerSeesOnlyOwnSites(t *testing.T) {
	e := setup(t)
	a, b := e.signup("a@example.com"), e.signup("b@example.com")

	status, site := e.as(a, "POST", "/v1/me/sites",
		`{"slug":"a-blog","name":"A","domains":["a.test"],"quota_chars_per_day":5,"max_new_posts_per_day":7,"status":"suspended"}`)
	if status != 201 || site["secret"] == nil || site["account_id"] == nil ||
		site["quota_chars_per_day"] != 0.0 || site["max_new_posts_per_day"] != 0.0 || site["status"] != "active" {
		t.Fatalf("create = %d %v", status, site)
	}
	id := site["id"].(string)

	if status, body := e.as(a, "GET", "/v1/me/sites/"+id, ""); status != 200 || body["slug"] != "a-blog" {
		t.Fatalf("owner get = %d %v", status, body)
	}
	if status, body := e.as(a, "GET", "/v1/me/sites", ""); status != 200 || len(body["list"].([]any)) != 1 {
		t.Fatalf("owner list = %d %v", status, body)
	}
	if status, body := e.as(b, "GET", "/v1/me/sites/"+id, ""); status != 404 {
		t.Fatalf("other account get = %d %v", status, body)
	}
	if status, body := e.as(b, "GET", "/v1/me/sites", ""); status != 200 || len(body["list"].([]any)) != 0 {
		t.Fatalf("other account list = %d %v", status, body)
	}
	if status, body := e.as(a, "GET", "/v1/me/sites/"+e.site.ID, ""); status != 404 {
		t.Fatalf("customer read an operator site: %d %v", status, body)
	}
	if e.site.AccountID != nil {
		t.Fatalf("operator site has account %v", *e.site.AccountID)
	}
	if status, body := e.call("GET", "/admin/sites", "admin-token", ""); status != 200 || len(body["list"].([]any)) != 2 {
		t.Fatalf("admin list = %d %v", status, body)
	}
}

func TestCrossSiteRequestsAreRejected(t *testing.T) {
	e := setup(t)
	a := e.signup("a@example.com")

	status, body := e.as(a, "POST", "/v1/me/sites", `{"slug":"x","name":"X","domains":["x.test"]}`,
		"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site")
	if status != 403 {
		t.Fatalf("cross-site write = %d %v", status, body)
	}
	if status, _ := e.call("POST", "/v1/auth/login", "", credentials("a@example.com", testPassword), "Sec-Fetch-Site", "cross-site"); status != 403 {
		t.Fatalf("cross-site login = %d", status)
	}

	resp := e.request("OPTIONS", "/v1/me/sites", "", "", "Origin", "https://evil.example")
	resp.Body.Close()
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("the account API answered a preflight: %v", resp.Header)
	}
	resp = e.request("OPTIONS", "/v1/resolve", "", "", "Origin", "https://blog.test")
	resp.Body.Close()
	if resp.StatusCode != 204 || resp.Header.Get("Access-Control-Allow-Origin") != "https://blog.test" {
		t.Fatalf("badge preflight = %d %v", resp.StatusCode, resp.Header)
	}
}

func TestAppPageIsServed(t *testing.T) {
	public, _ := newPlainServer(t)
	resp, err := http.Get(public + "/app/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(body), `src="app.js"`) {
		t.Fatalf("/app/ = %d %s", resp.StatusCode, body)
	}
}
