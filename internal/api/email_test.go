package api

import (
	"strings"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/mailer"
)

func nextMail(t *testing.T, f *mailer.Fake) mailer.Message {
	t.Helper()
	select {
	case m := <-f.C:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no mail was sent")
		return mailer.Message{}
	}
}

func tokenIn(t *testing.T, m mailer.Message, kind string) string {
	t.Helper()
	_, rest, ok := strings.Cut(m.Body, "http://pod.test/app/#/"+kind+"/")
	if !ok {
		t.Fatalf("no %s link in %q", kind, m.Body)
	}
	return strings.Fields(rest)[0]
}

func (e *env) login(email, password string) string {
	e.t.Helper()
	cookie, _ := sessionOf(e.t, e.request("POST", "/v1/auth/login", "", credentials(email, password)))
	return cookie
}

func TestEmailVerificationAndReset(t *testing.T) {
	e := setup(t)
	f := mailer.NewFake()
	e.s.Mail = f
	const email, second, third = "a@example.com", "second password!", "third password!!"
	site := `{"name":"A","slug":"a-site","domains":["a.test"]}`
	post := func(path, body string, want int) {
		t.Helper()
		if status, got := e.call("POST", path, "", body); status != want {
			t.Fatalf("POST %s = %d %v, want %d", path, status, got, want)
		}
	}

	resp := e.request("POST", "/v1/auth/signup", "", credentials(email, testPassword))
	resp.Body.Close()
	if resp.StatusCode != 202 || len(resp.Cookies()) != 0 {
		t.Fatalf("signup with mail = %d, cookies %v", resp.StatusCode, resp.Cookies())
	}
	tokenIn(t, nextMail(t, f), "verify")

	post("/v1/auth/signup", credentials(email, second), 202)
	if m := nextMail(t, f); m.Subject != "You already have an account" {
		t.Fatalf("re-signup of an unconfirmed address = %+v", m)
	}
	if status, _ := e.call("POST", "/v1/auth/login", "", credentials(email, second)); status != 401 {
		t.Fatal("re-signup replaced the password:", status)
	}

	cookie := e.login(email, testPassword)
	if _, me := e.as(cookie, "GET", "/v1/me", ""); me["needs_email_verification"] != true {
		t.Fatalf("unverified me = %v", me)
	}
	if status, body := e.as(cookie, "POST", "/v1/me/sites", site); status != 403 {
		t.Fatalf("unverified site = %d %v", status, body)
	}
	if status, _ := e.as(cookie, "POST", "/v1/me/verify-email", ""); status != 200 {
		t.Fatal("resend", status)
	}
	token := tokenIn(t, nextMail(t, f), "verify")

	post("/v1/auth/verify", `{"token":"`+token+`"}`, 200)
	post("/v1/auth/verify", `{"token":"`+token+`"}`, 400)
	if _, me := e.as(cookie, "GET", "/v1/me", ""); me["needs_email_verification"] != false {
		t.Fatalf("verified me = %v", me)
	}
	status, created := e.as(cookie, "POST", "/v1/me/sites", site)
	if status != 201 {
		t.Fatalf("verified site = %d %v", status, created)
	}
	if status, body := e.as(cookie, "PATCH", "/v1/me/sites/"+created["id"].(string), `{"feed_image_url":"https://cdn.test/cover.png"}`); status != 400 {
		t.Fatalf("artwork before a verified domain = %d %v", status, body)
	}

	post("/v1/auth/signup", credentials(email, "an attacker's password"), 202)
	if m := nextMail(t, f); m.Subject != "You already have an account" || m.To != email {
		t.Fatalf("mail for an existing account = %+v", m)
	}
	e.login(email, testPassword)

	post("/v1/auth/forgot", `{"email":"nobody@example.com"}`, 200)
	post("/v1/auth/forgot", `{"email":"`+email+`"}`, 200)
	m := nextMail(t, f)
	if m.To != email {
		t.Fatalf("reset mail went to %q", m.To)
	}
	reset := tokenIn(t, m, "reset")
	post("/v1/auth/reset", `{"token":"`+reset+`","password":"short"}`, 400)
	post("/v1/auth/reset", `{"token":"`+reset+`","password":"`+third+`"}`, 200)
	post("/v1/auth/reset", `{"token":"`+reset+`","password":"`+third+`"}`, 400)
	if status, _ := e.as(cookie, "GET", "/v1/me", ""); status != 401 {
		t.Fatal("old session survived a reset:", status)
	}
	cookie = e.login(email, third)

	_, me := e.as(cookie, "GET", "/v1/me", "")
	id, _ := me["id"].(string)
	status, body := e.admin("POST", "/admin/accounts/"+id+"/reset-link", "")
	url, _ := body["url"].(string)
	if status != 200 || !strings.HasPrefix(url, "http://pod.test/app/#/reset/") {
		t.Fatalf("reset link = %d %v", status, body)
	}
	post("/v1/auth/reset", `{"token":"`+strings.TrimPrefix(url, "http://pod.test/app/#/reset/")+`","password":"`+second+`"}`, 200)
	if status, _ := e.admin("POST", "/admin/accounts/00000000-0000-0000-0000-000000000000/reset-link", ""); status != 404 {
		t.Fatal("reset link for a missing account:", status)
	}

	e.s.Cfg.BlockedEmailDomains = []string{"mailinator.com"}
	post("/v1/auth/signup", credentials("x@mailinator.com", testPassword), 400)
}
