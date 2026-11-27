package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/markbates/goth"
	"github.com/markbates/goth/providers/github"
	"golang.org/x/crypto/bcrypt"

	"github.com/SwastikGorai/PagePlayer/internal/store"
)

type fakeGitHub struct {
	userID string
	emails string
}

func (e *env) withGitHub(t *testing.T, gh *fakeGitHub) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			w.Write([]byte(`{"access_token":"gh-token","token_type":"bearer"}`))
		case "/user":
			w.Write([]byte(`{"id":` + gh.userID + `,"login":"someone","email":"public@example.com"}`))
		case "/emails":
			if r.Header.Get("Authorization") != "Bearer gh-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Write([]byte(gh.emails))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(fake.Close)
	before := githubEmailsURL
	githubEmailsURL = fake.URL + "/emails"
	t.Cleanup(func() { githubEmailsURL = before })
	e.s.Logins = map[string]goth.Provider{"github": github.NewCustomisedURL("id", "secret", e.srv.URL+"/v1/auth/github/callback",
		fake.URL+"/authorize", fake.URL+"/token", fake.URL+"/user", fake.URL+"/emails")}
}

func (e *env) providerLogin(t *testing.T, tamper bool) (string, string) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(e.srv.URL + "/v1/auth/github/start")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	to, _ := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusFound || to.Path != "/authorize" {
		t.Fatalf("start = %d %s", resp.StatusCode, to)
	}
	state := to.Query().Get("state")
	if tamper {
		state += "x"
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/v1/auth/github/callback?code=c&state="+state, nil)
	for _, c := range resp.Cookies() {
		req.AddCookie(c)
	}
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return resp.Header.Get("Location"), c.Name + "=" + c.Value
		}
	}
	return resp.Header.Get("Location"), ""
}

func TestProviderLogin(t *testing.T) {
	e := setup(t)
	gh := &fakeGitHub{userID: "42", emails: `[{"email":"other@example.com","primary":false,"verified":true},{"email":"new@example.com","primary":true,"verified":true}]`}
	e.withGitHub(t, gh)

	if _, plans := e.call("GET", "/v1/plans", "", ""); len(plans["providers"].([]any)) != 1 {
		t.Fatalf("providers = %v", plans["providers"])
	}
	where, cookie := e.providerLogin(t, false)
	if where != "/app/#/" || cookie == "" {
		t.Fatalf("callback = %q %q", where, cookie)
	}
	_, me := e.as(cookie, "GET", "/v1/me", "")
	if me["email"] != "new@example.com" || me["has_password"] != false || me["needs_email_verification"] != false {
		t.Fatalf("me = %v", me)
	}
	if status, _ := e.as(cookie, "PATCH", "/v1/me", `{"current_password":"","new_password":"`+testPassword+`"}`); status != 200 {
		t.Fatal("set a first password:", status)
	}
	e.login("new@example.com", testPassword)

	gh.emails = `[{"email":"changed@example.com","primary":true,"verified":true}]`
	if _, again := e.providerLogin(t, false); again == "" {
		t.Fatal("a linked identity did not sign in again")
	}

	if where, cookie := e.providerLogin(t, true); cookie != "" || !strings.Contains(where, "login_error=") {
		t.Fatalf("tampered state = %q %q", where, cookie)
	}
}

func TestProviderLoginTakesOverAnUnconfirmedAccount(t *testing.T) {
	e := setup(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	squatter, err := e.s.DB.CreateAccount(ctx, "victim@example.com", string(hash), store.AccountActive)
	if err != nil {
		t.Fatal(err)
	}
	old := e.login("victim@example.com", testPassword)
	e.withGitHub(t, &fakeGitHub{userID: "7", emails: `[{"email":"victim@example.com","primary":true,"verified":true}]`})

	_, cookie := e.providerLogin(t, false)
	if _, me := e.as(cookie, "GET", "/v1/me", ""); me["id"] != squatter.ID || me["has_password"] != false {
		t.Fatalf("me = %v", me)
	}
	if status, _ := e.call("POST", "/v1/auth/login", "", credentials("victim@example.com", testPassword)); status != 401 {
		t.Fatal("the squatter's password still works:", status)
	}
	if status, _ := e.as(old, "GET", "/v1/me", ""); status != 401 {
		t.Fatal("the squatter's session survived:", status)
	}
}

func TestProviderLoginRefusals(t *testing.T) {
	e := setup(t)
	gh := &fakeGitHub{userID: "9", emails: `[{"email":"unverified@example.com","primary":true,"verified":false}]`}
	e.withGitHub(t, gh)
	if where, cookie := e.providerLogin(t, false); cookie != "" || !strings.Contains(where, "verified") {
		t.Fatalf("unverified email = %q %q", where, cookie)
	}

	gh.emails = `[{"email":"late@example.com","primary":true,"verified":true}]`
	e.s.Cfg.SignupMode = ""
	if where, cookie := e.providerLogin(t, false); cookie != "" || !strings.Contains(where, "closed") {
		t.Fatalf("closed signups = %q %q", where, cookie)
	}

	if status, _ := e.call("GET", "/v1/auth/google/start", "", ""); status != 404 {
		t.Fatal("a disabled provider answered", status)
	}
}
