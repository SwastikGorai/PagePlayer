package api

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/cashfree"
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
		Fetcher: &extract.Fetcher{AllowPrivate: true}, Cashfree: cashfree.NewFake("test-webhook-secret"),
		Cfg: service.Config{PublicBaseURL: "http://pod.test", AudioBaseURL: "http://audio.test/audio", PlaybackMode: "auto",
			RevalidateTTL: time.Hour, Version: "test", SignupMode: "open", SessionTTL: time.Hour,
			BillingOn: true, BillingTrial: 7 * 24 * time.Hour, BillingGrace: 72 * time.Hour, CashfreeEnv: "sandbox"},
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

func TestBillingViewAndPreview(t *testing.T) {
	e := setupBilling(t)
	pro := e.syncedPlan("pro", 500)
	a := e.signup("a@example.com")

	status, view := e.as(a, "GET", "/v1/me/billing", "")
	if status != http.StatusOK || view["status"] != "none" || view["plan"].(map[string]any)["slug"] != "free" {
		t.Fatalf("view before anything = %d %v", status, view)
	}
	if view["payments"] == nil {
		t.Fatalf("payments must be a list: %v", view)
	}
	_, me := e.as(a, "GET", "/v1/me", "")
	billing := me["billing"].(map[string]any)
	if billing["on"] != true || billing["status"] != "none" {
		t.Fatalf("me.billing = %v", billing)
	}

	if status, _ := e.as(a, "POST", "/v1/me/billing/trial", `{"plan_id":"`+pro.ID+`"}`); status != http.StatusOK {
		t.Fatalf("start trial = %d", status)
	}
	_, view = e.as(a, "GET", "/v1/me/billing", "")
	if view["status"] != "trial" || view["trial_ends_at"] == nil || view["plan"].(map[string]any)["slug"] != "pro" {
		t.Fatalf("view on trial = %v", view)
	}
	_, me = e.as(a, "GET", "/v1/me", "")
	if me["billing"].(map[string]any)["status"] != "trial" {
		t.Fatalf("me.billing on trial = %v", me["billing"])
	}

	status, preview := e.as(a, "GET", "/v1/me/billing/preview?plan_id="+pro.ID, "")
	if status != http.StatusOK || preview["next_charge_iso"] == nil || preview["next_charge_approx"] != false || preview["price_cents"] != 500.0 {
		t.Fatalf("preview on trial = %d %v", status, preview)
	}
	if status, preview := e.as(a, "GET", "/v1/me/billing/preview?plan_id="+e.plan("free")["id"].(string), ""); status != http.StatusBadRequest {
		t.Fatalf("preview of an unpriced plan = %d %v", status, preview)
	}

	// a lapsed trial reads trial_ended
	if _, err := e.s.DB.Pool.Exec(ctx, `UPDATE billing_subscriptions SET trial_ends_at = now() - interval '1 day' WHERE account_id = (SELECT id FROM accounts WHERE email = 'a@example.com')`); err != nil {
		t.Fatal(err)
	}
	_, view = e.as(a, "GET", "/v1/me/billing", "")
	if view["status"] != "trial_ended" {
		t.Fatalf("view after the trial = %v", view)
	}
	_, me = e.as(a, "GET", "/v1/me", "")
	if me["billing"].(map[string]any)["status"] != "trial_ended" {
		t.Fatalf("me.billing after the trial = %v", me["billing"])
	}
	if me["plan"].(map[string]any)["slug"] != "free" {
		t.Fatalf("the plan shown must be the effective one: %v", me["plan"])
	}
}

func TestPublicPlansCarryBilling(t *testing.T) {
	e := setupBilling(t)
	e.syncedPlan("pro", 500)
	if _, err := e.s.DB.Pool.Exec(ctx, `UPDATE plans SET price_cents = 500 WHERE slug = 'free'`); err != nil {
		t.Fatal(err)
	}

	_, body := e.call("GET", "/v1/plans", "", "")
	billing := body["billing"].(map[string]any)
	if billing["on"] != true || billing["trial_days"] != 7.0 {
		t.Fatalf("billing block = %v", billing)
	}
	plans := body["plans"].([]any)
	bySlug := map[string]map[string]any{}
	for _, p := range plans {
		plan := p.(map[string]any)
		bySlug[plan["slug"].(string)] = plan
	}
	if bySlug["pro"]["purchasable"] != true || bySlug["pro"]["price_cents"] != 500.0 {
		t.Fatalf("pro = %v", bySlug["pro"])
	}
	if bySlug["free"]["purchasable"] != false || bySlug["free"]["price_cents"] != 500.0 {
		t.Fatalf("free = %v", bySlug["free"])
	}

	plain := setup(t)
	_, body = plain.call("GET", "/v1/plans", "", "")
	if billing := body["billing"].(map[string]any); billing["on"] != false {
		t.Fatalf("billing block without cashfree = %v", billing)
	}
}

func TestAdminPlanPricing(t *testing.T) {
	e := setupBilling(t)
	status, pro := e.admin("POST", "/admin/plans", `{"slug":"pro","name":"Pro","max_sites":3}`)
	if status != http.StatusCreated {
		t.Fatalf("create pro = %d %v", status, pro)
	}
	proID := pro["id"].(string)

	if status, body := e.admin("PATCH", "/admin/plans/"+proID, `{"price_cents":5}`); status != http.StatusBadRequest {
		t.Fatalf("price under the minimum = %d %v", status, body)
	}
	if status, body := e.admin("PATCH", "/admin/plans/"+e.plan("free")["id"].(string), `{"price_cents":500}`); status != http.StatusBadRequest {
		t.Fatalf("pricing the default = %d %v", status, body)
	}

	// an account already on the plan is grandfathered by the first price
	a := e.signup("a@example.com")
	if err := e.s.DB.UpdateAccount(ctx, accountIDOf(e, a), proID, "active"); err != nil {
		t.Fatal(err)
	}
	status, body := e.admin("PATCH", "/admin/plans/"+proID, `{"price_cents":500}`)
	if status != http.StatusOK || body["grandfathered"] != 1.0 || body["price_cents"] != 500.0 {
		t.Fatalf("first price = %d %v", status, body)
	}
	row, err := e.s.DB.BillingRowByAccount(ctx, accountIDOf(e, a))
	if err != nil || row.Status != "granted" {
		t.Fatalf("grandfathered row = %+v, %v", row, err)
	}

	// unpricing is refused while a non-granted row still references the plan
	b := e.signup("b@example.com")
	ends := time.Now().Add(24 * time.Hour)
	storetest.BillingRow(t, e.s.DB, store.BillingRow{AccountID: accountIDOf(e, b), PlanID: proID,
		Status: store.BillingTrial, TrialEndsAt: &ends})
	if status, body := e.admin("PATCH", "/admin/plans/"+proID, `{"price_cents":null}`); status != http.StatusBadRequest {
		t.Fatalf("unpricing a plan in use = %d %v", status, body)
	}

	// a granted row alone does not block unpricing
	if _, err := e.s.DB.Pool.Exec(ctx, `DELETE FROM billing_subscriptions WHERE account_id = $1`, accountIDOf(e, b)); err != nil {
		t.Fatal(err)
	}
	if status, body := e.admin("PATCH", "/admin/plans/"+proID, `{"price_cents":null}`); status != http.StatusOK || body["price_cents"] != nil {
		t.Fatalf("unpricing with only granted rows = %d %v", status, body)
	}
}

func accountIDOf(e *env, cookie string) string {
	e.t.Helper()
	_, me := e.as(cookie, "GET", "/v1/me", "")
	return me["id"].(string)
}

func TestBillingWebhook(t *testing.T) {
	e := setupBilling(t)
	a := e.signup("a@example.com")
	body := `{"type":"SUBSCRIPTION_STATUS","data":{"subscription_id":"pp-` + accountIDOf(e, a) + `-1"}}`
	now := strconv.FormatInt(time.Now().Unix(), 10)
	signed := func(secret, timestamp, body string) []string {
		return []string{"x-webhook-timestamp", timestamp, "x-webhook-signature", cashfree.Signature(secret, timestamp, body)}
	}

	if status, resp := e.call("POST", "/v1/billing/webhook", "", body, signed("test-webhook-secret", now, body)...); status != http.StatusOK {
		t.Fatalf("signed webhook = %d %v", status, resp)
	}
	if status, resp := e.call("POST", "/v1/billing/webhook", "", body, signed("test-webhook-secret", now, body)...); status != http.StatusOK {
		t.Fatalf("replayed webhook = %d %v", status, resp)
	}

	old := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	for _, tc := range []struct {
		name    string
		body    string
		headers []string
	}{
		{"wrong secret", body, signed("other", now, body)},
		{"tampered body", body + " ", signed("test-webhook-secret", now, body)},
		{"stale timestamp", body, signed("test-webhook-secret", old, body)},
		{"missing headers", body, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if status, resp := e.call("POST", "/v1/billing/webhook", "", tc.body, tc.headers...); status != http.StatusBadRequest {
				t.Fatalf("status = %d %v", status, resp)
			}
		})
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
	if status, _ := e.as(a, "POST", "/v1/me/billing/subscribe", `{}`); status != http.StatusNotFound {
		t.Fatalf("subscribe with billing off = %d, want 404", status)
	}
	if status, _ := e.as(a, "POST", "/v1/me/billing/checkout/cancel", `{}`); status != http.StatusNotFound {
		t.Fatalf("checkout cancel with billing off = %d, want 404", status)
	}
	if status, _ := e.call("POST", "/v1/billing/webhook", "", `{}`); status != http.StatusNotFound {
		t.Fatalf("webhook with billing off = %d, want 404", status)
	}
}

func TestSubscribeEndpoint(t *testing.T) {
	e := setupBilling(t)
	pro := e.syncedPlan("pro", 500)
	a := e.signup("a@example.com")

	status, body := e.as(a, "POST", "/v1/me/billing/subscribe",
		`{"plan_id":"`+pro.ID+`","phone":"+15550001111","name":"A"}`)
	if status != http.StatusOK {
		t.Fatalf("subscribe = %d %v", status, body)
	}
	if body["subscription_session_id"] == nil || body["cf_env"] != "sandbox" ||
		body["next_charge_iso"] != nil || body["next_charge_approx"] != true {
		t.Fatalf("subscribe view = %v", body)
	}

	// a fresh pending refuses a second checkout
	if status, _ := e.as(a, "POST", "/v1/me/billing/subscribe", `{"plan_id":"`+pro.ID+`","phone":"+15550001111"}`); status != http.StatusConflict {
		t.Fatalf("double subscribe = %d, want 409", status)
	}

	// validation and unknown plans
	if status, _ := e.as(a, "POST", "/v1/me/billing/subscribe", `{"plan_id":"`+pro.ID+`"}`); status != http.StatusBadRequest {
		t.Fatalf("missing phone = %d, want 400", status)
	}
	if status, _ := e.as(a, "POST", "/v1/me/billing/subscribe", `{"plan_id":"not-a-uuid","phone":"+15550001111"}`); status != http.StatusNotFound {
		t.Fatalf("bad plan = %d, want 404", status)
	}

	// the back-out button drops only the pending checkout
	if status, body := e.as(a, "POST", "/v1/me/billing/checkout/cancel", `{}`); status != http.StatusOK {
		t.Fatalf("checkout cancel = %d %v", status, body)
	}
	if status, body := e.as(a, "GET", "/v1/me/billing", ""); status != http.StatusOK || body["status"] != "none" {
		t.Fatalf("billing after cancel = %d %v", status, body)
	}
}

func TestSyncPlanEndpoint(t *testing.T) {
	e := setupBilling(t)
	status, pro := e.admin("POST", "/admin/plans", `{"slug":"pro","name":"Pro","max_sites":3}`)
	if status != http.StatusCreated {
		t.Fatalf("create plan = %d %v", status, pro)
	}
	proID := pro["id"].(string)
	if status, _ := e.admin("POST", "/admin/plans/"+proID+"/cashfree", ""); status != http.StatusBadRequest {
		t.Fatalf("sync without a price = %d, want 400", status)
	}
	if status, _ := e.admin("PATCH", "/admin/plans/"+proID, `{"price_cents":500}`); status != http.StatusOK {
		t.Fatalf("price the plan = %d", status)
	}
	status, body := e.admin("POST", "/admin/plans/"+proID+"/cashfree", "")
	if status != http.StatusOK || body["cashfree_plan_id"] != "pp-plan-pro-500-1" {
		t.Fatalf("sync = %d %v", status, body)
	}

	// billing off: the route answers 404
	plain := setup(t)
	if status, _ := plain.admin("POST", "/admin/plans/"+plain.plan("free")["id"].(string)+"/cashfree", ""); status != http.StatusNotFound {
		t.Fatalf("sync with billing off = %d, want 404", status)
	}
}
