package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/extract"
	"github.com/SwastikGorai/PagePlayer/internal/mailer"
	"github.com/SwastikGorai/PagePlayer/internal/queue"
	"github.com/SwastikGorai/PagePlayer/internal/service"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
	"github.com/SwastikGorai/PagePlayer/internal/worker"
)

func setupBilling(t *testing.T) *env {
	t.Helper()
	db, _ := storetest.Open(t)
	q := queue.New(db.Pool)
	blobs := store.NewMem()
	s := &service.Service{
		DB: db, Queue: q, Blobs: blobs, Submit: &worker.Submitter{DB: db, Queue: q, DefaultCap: 3},
		Fetcher: &extract.Fetcher{AllowPrivate: true},
		Cfg: service.Config{PublicBaseURL: "http://pod.test", AudioBaseURL: "http://audio.test/audio", PlaybackMode: "auto",
			RevalidateTTL: time.Hour, Version: "test", SignupMode: "open", SessionTTL: time.Hour,
			BillingOn: true, BillingTrial: 7 * 24 * time.Hour, BillingGrace: 72 * time.Hour},
	}
	public, admin := routers(s, "admin-token")
	e := &env{t: t, s: s, srv: httptest.NewServer(public), adm: httptest.NewServer(admin), blob: blobs}
	t.Cleanup(e.srv.Close)
	t.Cleanup(e.adm.Close)
	return e
}

func (e *env) syncedPlan(slug string, cents int) store.Plan {
	e.t.Helper()
	plan, _, err := e.s.DB.SavePlan(ctx, store.Plan{Slug: slug, Name: slug, IsPublic: true, MaxSites: 3})
	if err != nil {
		e.t.Fatal(err)
	}
	return storetest.SyncedPlan(e.t, e.s.DB, plan, cents)
}

func TestTrialEndpoint(t *testing.T) {
	e := setupBilling(t)
	pro := e.syncedPlan("pro", 500)
	a := e.signup("a@example.com")

	status, body := e.as(a, "POST", "/v1/me/billing/trial", `{"plan_id":"`+pro.ID+`"}`)
	if status != http.StatusOK || body["error"] != nil {
		t.Fatalf("start trial = %d %v", status, body)
	}
	if _, me := e.as(a, "GET", "/v1/me", ""); me["plan_slug"] != "pro" {
		t.Fatalf("me.plan_slug = %v", me["plan_slug"])
	}

	if status, body := e.as(a, "POST", "/v1/me/billing/trial", `{"plan_id":"`+pro.ID+`"}`); status != http.StatusConflict {
		t.Fatalf("second trial = %d %v", status, body)
	}
	if status, body := e.as(a, "POST", "/v1/me/billing/trial", `{"plan_id":"not-a-uuid"}`); status != http.StatusNotFound {
		t.Fatalf("bad plan id = %d %v", status, body)
	}
	if status, body := e.as(a, "POST", "/v1/me/billing/trial", `{"plan_id":"`+e.plan("free")["id"].(string)+`"}`); status != http.StatusBadRequest {
		t.Fatalf("unpriced plan = %d %v", status, body)
	}

	// a session without a verified address, once the server sends mail
	b := e.signup("b@example.com")
	e.s.Mail = mailer.NewFake()
	if status, body := e.as(b, "POST", "/v1/me/billing/trial", `{"plan_id":"`+pro.ID+`"}`); status != http.StatusForbidden {
		t.Fatalf("unverified trial = %d %v", status, body)
	}
}

func TestBillingRoutesStayOffWithoutCashfree(t *testing.T) {
	e := setup(t)
	a := e.signup("a@example.com")
	if status, _ := e.as(a, "POST", "/v1/me/billing/trial", `{}`); status != http.StatusNotFound {
		t.Fatalf("trial with billing off = %d, want 404", status)
	}
	if status, _ := e.as(a, "GET", "/v1/me/billing", ""); status != http.StatusNotFound {
		t.Fatalf("billing view with billing off = %d, want 404", status)
	}
}
