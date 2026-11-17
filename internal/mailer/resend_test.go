package mailer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResendSendsViaHTTPAPI(t *testing.T) {
	type call struct {
		method, path, auth string
		body               []byte
	}
	got := make(chan call, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Write([]byte(`{"id":"49a3999c-0ce1-4e6e-a545-b6f2600df849"}`))
		got <- call{r.Method, r.URL.Path, r.Header.Get("Authorization"), body}
	}))
	defer srv.Close()

	m, err := NewResend("re_test", "PagePlayer <noreply@pod.test>")
	if err != nil {
		t.Fatal(err)
	}
	m.endpoint = srv.URL
	if err := m.Send(context.Background(), "a@example.com", "Confirm your email", "line one\nhttp://pod.test/app/#/verify/abc"); err != nil {
		t.Fatal(err)
	}
	c := <-got
	if c.method != http.MethodPost || c.path != "/emails" {
		t.Errorf("request was %s %s, want POST /emails", c.method, c.path)
	}
	if c.auth != "Bearer re_test" {
		t.Errorf("Authorization = %q, want %q", c.auth, "Bearer re_test")
	}
	var payload struct {
		From    string `json:"from"`
		To      string `json:"to"`
		Subject string `json:"subject"`
		HTML    string `json:"html"`
		Text    string `json:"text"`
	}
	if err := json.Unmarshal(c.body, &payload); err != nil {
		t.Fatalf("body is not JSON: %v\n%s", err, c.body)
	}
	if payload.From != `"PagePlayer" <noreply@pod.test>` || payload.To != "a@example.com" || payload.Subject != "Confirm your email" {
		t.Errorf("payload = %+v", payload)
	}
	if payload.Text != "line one\nhttp://pod.test/app/#/verify/abc" {
		t.Errorf("text = %q", payload.Text)
	}
	for _, want := range []string{`href="http://pod.test/app/#/verify/abc"`, "Confirm email"} {
		if !strings.Contains(payload.HTML, want) {
			t.Errorf("html missing %q:\n%s", want, payload.HTML)
		}
	}
}

func TestResendFromWithoutDisplayNameIsBareAddress(t *testing.T) {
	got := make(chan []byte, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Write([]byte(`{}`))
		got <- body
	}))
	defer srv.Close()

	m, err := NewResend("re_test", "noreply@pod.test")
	if err != nil {
		t.Fatal(err)
	}
	m.endpoint = srv.URL
	if err := m.Send(context.Background(), "a@example.com", "Confirm your email", "line one"); err != nil {
		t.Fatal(err)
	}
	var payload struct {
		From string `json:"from"`
	}
	if err := json.Unmarshal(<-got, &payload); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if payload.From != "noreply@pod.test" {
		t.Errorf("from = %q, want %q without angle brackets", payload.From, "noreply@pod.test")
	}
}

func TestResendReportsAPIErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		w.Write([]byte(`{"name":"validation_error","message":"You can only send testing emails to your own email address"}`))
	}))
	defer srv.Close()

	m, err := NewResend("re_test", "PagePlayer <noreply@pod.test>")
	if err != nil {
		t.Fatal(err)
	}
	m.endpoint = srv.URL
	err = m.Send(context.Background(), "a@example.com", "Confirm your email", "line one")
	if err == nil {
		t.Fatal("Send accepted a 422 response")
	}
	if !strings.Contains(err.Error(), "422") {
		t.Errorf("error %q does not mention 422", err)
	}
}

func TestNewResendRejectsBadSettings(t *testing.T) {
	if _, err := NewResend("", "a@b.test"); err == nil {
		t.Error("NewResend accepted an empty API key")
	}
	if _, err := NewResend("re_x", "not an address"); err == nil {
		t.Error("NewResend accepted a bad from address")
	}
}
