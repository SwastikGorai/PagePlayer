package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/cashfree"
	"github.com/SwastikGorai/PagePlayer/internal/mailer"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
)

var bctx = context.Background()

func billingService(t *testing.T) (*Service, *store.DB) {
	t.Helper()
	db, _ := storetest.Open(t)
	s := &Service{DB: db, Cashfree: cashfree.NewFake(""), Cfg: Config{
		BillingOn: true, BillingTrial: 7 * 24 * time.Hour, BillingGrace: 72 * time.Hour, CashfreeEnv: "sandbox",
	}}
	return s, db
}

func syncedPro(t *testing.T, db *store.DB) store.Plan {
	t.Helper()
	plan, _, err := db.SavePlan(bctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, MaxSites: 3})
	if err != nil {
		t.Fatal(err)
	}
	return storetest.SyncedPlan(t, db, plan, 500)
}

func verified(t *testing.T, db *store.DB, email string) store.Account {
	t.Helper()
	a := storetest.Account(t, db, email)
	if err := db.MarkEmailVerified(bctx, a.ID); err != nil {
		t.Fatal(err)
	}
	a, _ = db.AccountByID(bctx, a.ID)
	return a
}

func kindOf(err error) Kind {
	var known *Error
	if errors.As(err, &known) {
		return known.Kind
	}
	return 0
}

func TestStartTrial(t *testing.T) {
	s, db := billingService(t)
	free, _ := db.PlanBySlug(bctx, "free")
	pro := syncedPro(t, db)
	a := verified(t, db, "a@test")

	if err := s.StartTrial(bctx, a, pro.ID); err != nil {
		t.Fatal(err)
	}
	row, err := db.BillingRowByAccount(bctx, a.ID)
	if err != nil || row.Status != store.BillingTrial || row.TrialEndsAt == nil {
		t.Fatalf("row = %+v, %v", row, err)
	}
	if row.TrialEndsAt.Sub(time.Now()) < 6*24*time.Hour || row.FallbackPlanID == nil || *row.FallbackPlanID != free.ID {
		t.Fatalf("trial end or fallback = %+v", row)
	}
	got, _ := db.AccountByID(bctx, a.ID)
	if got.PlanID != pro.ID {
		t.Fatalf("account stayed on %s", got.PlanID)
	}
}

func TestStartTrialEligibilityMatrix(t *testing.T) {
	s, db := billingService(t)
	free, _ := db.PlanBySlug(bctx, "free")
	pro := syncedPro(t, db)
	live, pendingID := "pp-live-1", "pp-pending-1"
	future := time.Now().Add(24 * time.Hour)

	for i, tc := range []struct {
		row  *store.BillingRow
		want Kind
	}{
		{nil, 0},
		{&store.BillingRow{Status: store.BillingPending, PendingSubscriptionID: &pendingID, PendingPlanID: &pro.ID}, 0},
		{&store.BillingRow{Status: store.BillingGranted}, Conflict},
		{&store.BillingRow{Status: store.BillingRevoked}, Conflict},
		{&store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &future}, Conflict},
		{&store.BillingRow{Status: store.BillingTrial}, Conflict},
		{&store.BillingRow{Status: store.BillingActive}, Conflict},
		{&store.BillingRow{Status: store.BillingPaused}, Conflict},
		{&store.BillingRow{Status: store.BillingPastDue}, Conflict},
		{&store.BillingRow{Status: store.BillingCanceled, MandateChargedAt: &future}, Conflict},
		{&store.BillingRow{Status: store.BillingEnded}, Conflict},
		{&store.BillingRow{Status: store.BillingActive, SubscriptionID: &live}, Conflict},
	} {
		a := verified(t, db, fmt.Sprintf("a%d@test", i))
		if tc.row != nil {
			row := *tc.row
			row.AccountID, row.PlanID, row.FallbackPlanID = a.ID, pro.ID, &free.ID
			storetest.BillingRow(t, db, row)
		}
		err := s.StartTrial(bctx, a, pro.ID)
		if kindOf(err) != tc.want {
			t.Fatalf("case %d (%+v): err = %v, want kind %d", i, tc.row, err, tc.want)
		}
		if tc.want != 0 {
			continue
		}
		row, err := db.BillingRowByAccount(bctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.Status != store.BillingTrial || row.TrialEndsAt == nil || row.SubscriptionID != nil || row.PendingSubscriptionID != nil {
			t.Fatalf("case %d: row = %+v", i, row)
		}
	}
}

func TestStartTrialConvertsAbandonedCheckout(t *testing.T) {
	s, db := billingService(t)
	free, _ := db.PlanBySlug(bctx, "free")
	pro := syncedPro(t, db)
	a := verified(t, db, "a@test")
	pending := "pp-" + a.ID + "-1"
	price := 500
	cf := cashfree.NewFake("")
	s.Cashfree = cf
	storetest.BillingRow(t, db, store.BillingRow{
		AccountID: a.ID, PlanID: free.ID, Status: store.BillingPending,
		PendingSubscriptionID: &pending, PendingPlanID: &pro.ID, PendingPriceCents: &price,
	})

	if err := s.StartTrial(bctx, a, pro.ID); err != nil {
		t.Fatal(err)
	}
	row, _ := db.BillingRowByAccount(bctx, a.ID)
	if row.Status != store.BillingTrial || row.PendingSubscriptionID != nil || len(row.CancelRetryIDs) != 0 {
		t.Fatalf("converted row = %+v", row)
	}
	if len(cf.Cancelled) != 1 || cf.Cancelled[0] != pending {
		t.Fatalf("cancelled = %v", cf.Cancelled)
	}
}

func TestStartTrialKeepsFailedCancelForRetry(t *testing.T) {
	s, db := billingService(t)
	free, _ := db.PlanBySlug(bctx, "free")
	pro := syncedPro(t, db)
	a := verified(t, db, "a@test")
	pending := "pp-" + a.ID + "-1"
	cf := cashfree.NewFake("")
	cf.CancelErr = errors.New("cashfree is down")
	s.Cashfree = cf
	storetest.BillingRow(t, db, store.BillingRow{
		AccountID: a.ID, PlanID: free.ID, Status: store.BillingPending,
		PendingSubscriptionID: &pending, PendingPlanID: &pro.ID,
	})

	if err := s.StartTrial(bctx, a, pro.ID); err != nil {
		t.Fatal(err)
	}
	row, _ := db.BillingRowByAccount(bctx, a.ID)
	if row.Status != store.BillingTrial || len(row.CancelRetryIDs) != 1 || row.CancelRetryIDs[0] != pending {
		t.Fatalf("retry list = %v", row.CancelRetryIDs)
	}
}

func TestBillingForStatuses(t *testing.T) {
	s, db := billingService(t)
	pro := syncedPro(t, db)
	now := time.Now().Round(time.Microsecond)
	future, past := now.Add(24*time.Hour), now.Add(-72*time.Hour)
	price := 500

	for i, tc := range []struct {
		row     *store.BillingRow
		status  string
		next    bool
		stale   bool
		pending bool
	}{
		{nil, "none", false, false, false},
		{&store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &future}, "trial", false, false, false},
		{&store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &past}, "trial_ended", false, false, false},
		{&store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &past, CurrentPeriodEnd: &past}, "trial_ended", false, false, false},
		{&store.BillingRow{Status: store.BillingActive, CurrentPeriodEnd: &future, PriceCents: &price}, "active", true, false, false},
		{&store.BillingRow{Status: store.BillingActive, CurrentPeriodEnd: &past}, "ended", false, false, false},
		{&store.BillingRow{Status: store.BillingPaused, CurrentPeriodEnd: &past}, "ended", false, false, false},
		{&store.BillingRow{Status: store.BillingCanceled, CurrentPeriodEnd: &future}, "canceled", false, false, false},
		{&store.BillingRow{Status: store.BillingExpired, CurrentPeriodEnd: &future}, "card_expired", false, false, false},
		{&store.BillingRow{Status: store.BillingPastDue, CurrentPeriodEnd: &past}, "ended", false, false, false},
		{&store.BillingRow{Status: store.BillingGranted}, "granted", false, false, false},
		{&store.BillingRow{Status: store.BillingRevoked}, "revoked", false, false, false},
		{&store.BillingRow{Status: store.BillingPending}, "none", false, false, false},
		{&store.BillingRow{Status: store.BillingPending, PendingSubscriptionID: &tcPending}, "pending_auth", false, false, true},
	} {
		a := storetest.Account(t, db, fmt.Sprintf("v%d@test", i))
		if tc.row != nil {
			row := *tc.row
			row.AccountID, row.PlanID = a.ID, pro.ID
			row.PendingStartedAt = &now
			storetest.BillingRow(t, db, row)
		}
		view, err := s.BillingFor(bctx, a)
		if err != nil {
			t.Fatal(err)
		}
		if view.Status != tc.status {
			t.Fatalf("case %d: status = %s, want %s", i, view.Status, tc.status)
		}
		if (view.NextCharge != nil) != tc.next {
			t.Fatalf("case %d: next_charge = %+v", i, view.NextCharge)
		}
		if tc.next && (view.NextCharge.Iso == nil || !view.NextCharge.Iso.Equal(future)) {
			t.Fatalf("case %d: next_charge = %+v, want %v", i, view.NextCharge, future)
		}
		if view.StaleAuth != tc.stale || view.PendingCheckout != tc.pending {
			t.Fatalf("case %d: stale = %v, pending = %v", i, view.StaleAuth, view.PendingCheckout)
		}
		if view.Payments == nil {
			t.Fatalf("case %d: payments must be an empty list, not null", i)
		}
	}
}

var tcPending = "pp-pending-view"

func TestBillingForStaleAuth(t *testing.T) {
	s, db := billingService(t)
	pro := syncedPro(t, db)
	a := storetest.Account(t, db, "a@test")
	fresh, stale := time.Now(), time.Now().Add(-2*time.Minute)
	pending := "pp-pending-1"
	storetest.BillingRow(t, db, store.BillingRow{AccountID: a.ID, PlanID: pro.ID,
		Status: store.BillingPending, PendingSubscriptionID: &pending, PendingStartedAt: &stale})
	view, err := s.BillingFor(bctx, a)
	if err != nil || !view.StaleAuth {
		t.Fatalf("stale view = %+v, %v", view, err)
	}
	if _, err := db.Pool.Exec(bctx, `UPDATE billing_subscriptions SET pending_started_at = $2 WHERE account_id = $1`, a.ID, fresh); err != nil {
		t.Fatal(err)
	}
	view, err = s.BillingFor(bctx, a)
	if err != nil || view.StaleAuth || !view.PendingCheckout || view.Status != "pending_auth" {
		t.Fatalf("fresh view = %+v, %v", view, err)
	}
}

func TestBillingPreview(t *testing.T) {
	s, db := billingService(t)
	free, _ := db.PlanBySlug(bctx, "free")
	pro := syncedPro(t, db)
	a := verified(t, db, "a@test")

	// no row: the charge lands as soon as Cashfree can schedule it
	out, err := s.BillingPreview(bctx, a, pro.ID)
	if err != nil || out.NextChargeIso != nil || !out.NextChargeApprox || out.PriceCents != 500 {
		t.Fatalf("preview without a row = %+v, %v", out, err)
	}

	if err := s.StartTrial(bctx, a, pro.ID); err != nil {
		t.Fatal(err)
	}
	row, _ := db.BillingRowByAccount(bctx, a.ID)
	out, err = s.BillingPreview(bctx, a, pro.ID)
	if err != nil || out.NextChargeIso == nil || !out.NextChargeIso.Equal(*row.TrialEndsAt) || out.NextChargeApprox {
		t.Fatalf("preview on a running trial = %+v, %v", out, err)
	}

	// the trial ends too soon: the first charge clamps to the minimum lead
	ending := time.Now().Add(2 * time.Hour)
	if _, err := db.Pool.Exec(bctx, `UPDATE billing_subscriptions SET trial_ends_at = $2 WHERE account_id = $1`, a.ID, ending); err != nil {
		t.Fatal(err)
	}
	row, _ = db.BillingRowByAccount(bctx, a.ID)
	out, err = s.BillingPreview(bctx, a, pro.ID)
	if err != nil || out.NextChargeIso == nil || !out.NextChargeApprox || out.NextChargeIso.Sub(time.Now()) < time.Hour {
		t.Fatalf("preview on an ending trial = %+v, %v", out, err)
	}

	// no side effects: the preview leaves the row alone
	after, _ := db.BillingRowByAccount(bctx, a.ID)
	if !after.TrialEndsAt.Equal(*row.TrialEndsAt) || !after.UpdatedAt.Equal(row.UpdatedAt) {
		t.Fatalf("the preview changed the row: %+v", after)
	}

	// a future paid period wins over nothing
	b := verified(t, db, "b@test")
	period := time.Now().Add(20 * 24 * time.Hour).Round(time.Microsecond)
	storetest.BillingRow(t, db, store.BillingRow{AccountID: b.ID, PlanID: pro.ID,
		Status: store.BillingCanceled, CurrentPeriodEnd: &period, FallbackPlanID: &free.ID})
	out, err = s.BillingPreview(bctx, b, pro.ID)
	if err != nil || out.NextChargeIso == nil || !out.NextChargeIso.Equal(period) || out.NextChargeApprox {
		t.Fatalf("preview with a paid period = %+v, %v", out, err)
	}
}

func TestStartTrialRejectsBadPlansAndUnverified(t *testing.T) {
	s, db := billingService(t)
	private, _, err := db.SavePlan(bctx, store.Plan{Slug: "private", Name: "Private", IsPublic: false})
	if err != nil {
		t.Fatal(err)
	}
	private = storetest.SyncedPlan(t, db, private, 500)
	unsynced, _, err := db.SavePlan(bctx, store.Plan{Slug: "unsynced", Name: "Unsynced", IsPublic: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(bctx, `UPDATE plans SET price_cents = 500 WHERE id = $1`, unsynced.ID); err != nil {
		t.Fatal(err)
	}
	free, _ := db.PlanBySlug(bctx, "free")
	pro := syncedPro(t, db)

	a := verified(t, db, "a@test")
	for _, tc := range []struct {
		id   string
		want Kind
	}{
		{"", NotFound},
		{private.ID, Invalid},
		{unsynced.ID, Invalid},
		{free.ID, Invalid},
	} {
		if err := s.StartTrial(bctx, a, tc.id); kindOf(err) != tc.want {
			t.Fatalf("plan %q: err = %v, want kind %d", tc.id, err, tc.want)
		}
	}

	s.Mail = mailer.NewFake()
	if err := s.StartTrial(bctx, storetest.Account(t, db, "unverified@test"), pro.ID); kindOf(err) != Forbidden {
		t.Fatalf("unverified = %v", err)
	}
}

func TestSiteUpdateEnforcesEffectivePlan(t *testing.T) {
	s, db := billingService(t)
	plan, _, err := db.SavePlan(bctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, MaxSites: 3, Engines: []string{"chatterbox"}})
	if err != nil {
		t.Fatal(err)
	}
	pro := storetest.SyncedPlan(t, db, plan, 500)
	a := verified(t, db, "lapsed@test")
	if err := s.StartTrial(bctx, a, pro.ID); err != nil {
		t.Fatal(err)
	}
	site, err := db.CreateSite(bctx, store.Site{Slug: "lapsed", Name: "lapsed", SiteKey: "pk_l", SecretHash: "h",
		Domains: []string{"127.0.0.1"}, Engine: "chatterbox", Speed: 1, AccountID: &a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(bctx, `UPDATE billing_subscriptions SET trial_ends_at = now() - interval '1 hour' WHERE account_id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}

	kokoro, chatterbox := "kokoro", "chatterbox"
	if _, err := s.UpdateSiteFor(bctx, a.ID, site.ID, SiteInput{Engine: &kokoro}); err != nil {
		t.Fatalf("kokoro on the fallback plan = %v", err)
	}
	_, err = s.UpdateSiteFor(bctx, a.ID, site.ID, SiteInput{Engine: &chatterbox})
	if kindOf(err) != Invalid || !strings.Contains(err.Error(), "not in your plan") {
		t.Fatalf("chatterbox on a lapsed trial = %v", err)
	}
}

func TestDeleteAccountRefusesLiveMandate(t *testing.T) {
	s, db := billingService(t)
	free, _ := db.PlanBySlug(bctx, "free")
	pro := syncedPro(t, db)
	live1, live2, live3, pending, retry := "pp-live-1", "pp-live-2", "pp-live-3", "pp-pending-1", "pp-retry-1"
	future := time.Now().Add(24 * time.Hour)

	for i, tc := range []struct {
		row  *store.BillingRow
		want Kind
	}{
		{nil, 0},
		{&store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &future}, 0},
		{&store.BillingRow{Status: store.BillingActive, SubscriptionID: &live1}, Conflict},
		{&store.BillingRow{Status: store.BillingPastDue, SubscriptionID: &live2}, Conflict},
		{&store.BillingRow{Status: store.BillingPending, PendingSubscriptionID: &pending}, Conflict},
		{&store.BillingRow{Status: store.BillingTrial, CancelRetryIDs: []string{retry}}, Conflict},
		{&store.BillingRow{Status: store.BillingCanceled, SubscriptionID: &live3, CurrentPeriodEnd: &future}, 0},
	} {
		a := storetest.Account(t, db, fmt.Sprintf("d%d@test", i))
		if tc.row != nil {
			row := *tc.row
			row.AccountID, row.PlanID, row.FallbackPlanID = a.ID, pro.ID, &free.ID
			storetest.BillingRow(t, db, row)
		}
		if err := s.DeleteAccount(bctx, a.ID); kindOf(err) != tc.want {
			t.Fatalf("case %d (%+v): err = %v, want kind %d", i, tc.row, err, tc.want)
		}
	}
}

func TestUpdateAccountRejectsPricedPlanMove(t *testing.T) {
	s, db := billingService(t)
	pro := syncedPro(t, db)
	free, _ := db.PlanBySlug(bctx, "free")
	a := verified(t, db, "move@test")

	if _, err := s.UpdateAccount(bctx, a.ID, AccountInput{PlanID: &pro.ID}); kindOf(err) != Invalid || !strings.Contains(err.Error(), "grant flow") {
		t.Fatalf("move to a priced plan = %v", err)
	}
	if _, err := s.UpdateAccount(bctx, a.ID, AccountInput{PlanID: &free.ID}); err != nil {
		t.Fatalf("move to a free plan = %v", err)
	}
}

func TestPublicPlansTrialDaysRoundsUp(t *testing.T) {
	s, _ := billingService(t)
	s.Cfg.BillingTrial = 36 * time.Hour
	out, err := s.PublicPlans(bctx)
	if err != nil || !out.Billing.On || out.Billing.TrialDays != 2 {
		t.Fatalf("billing info = %+v, %v", out.Billing, err)
	}
}

func TestSubscribe(t *testing.T) {
	s, db := billingService(t)
	cf := s.Cashfree.(*cashfree.Fake)
	pro := syncedPro(t, db)
	a := verified(t, db, "a@test")

	out, err := s.Subscribe(bctx, a, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111", Name: "A"})
	if err != nil || out.SessionID == "" || out.CFEnv != "sandbox" || out.NextChargeIso != nil || !out.NextChargeApprox {
		t.Fatalf("subscribe = %+v %v", out, err)
	}
	row, _ := db.BillingRowByAccount(bctx, a.ID)
	if row.Status != store.BillingPending || row.PendingSubscriptionID == nil ||
		row.PendingPlanID == nil || *row.PendingPlanID != pro.ID || row.PendingPriceCents == nil || *row.PendingPriceCents != 500 {
		t.Fatalf("row = %+v", row)
	}
	if got, _ := db.AccountByID(bctx, a.ID); got.PlanID == pro.ID {
		t.Fatal("the account moved plans on a pending checkout")
	}
	in := cf.Created[0]
	if in.SubscriptionID != *row.PendingSubscriptionID || in.CustomerEmail != "a@test" || in.CustomerPhone != "+15550001111" ||
		in.PlanID != *pro.CashfreePlanID || in.AmountCents != 500 || in.FirstChargeTime != nil || in.ReturnURL == "" {
		t.Fatalf("cashfree input = %+v", in)
	}
	if !strings.HasPrefix(in.SubscriptionID, "pp-"+a.ID+"-") {
		t.Fatalf("subscription id = %s", in.SubscriptionID)
	}

	// a fresh pending refuses a second checkout (double-click guard)
	if _, err := s.Subscribe(bctx, a, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111"}); kindOf(err) != Conflict {
		t.Fatalf("double subscribe = %v", err)
	}
}

func TestSubscribeFirstChargeOnTrial(t *testing.T) {
	s, db := billingService(t)
	cf := s.Cashfree.(*cashfree.Fake)
	pro := syncedPro(t, db)
	a := verified(t, db, "a@test")
	if err := s.StartTrial(bctx, a, pro.ID); err != nil {
		t.Fatal(err)
	}
	row, _ := db.BillingRowByAccount(bctx, a.ID)

	out, err := s.Subscribe(bctx, a, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111"})
	if err != nil {
		t.Fatal(err)
	}
	if out.NextChargeIso == nil || !out.NextChargeIso.Equal(*row.TrialEndsAt) || out.NextChargeApprox {
		t.Fatalf("next charge = %+v (trial ends %v)", out, row.TrialEndsAt)
	}
	if cf.Created[0].FirstChargeTime == nil || !cf.Created[0].FirstChargeTime.Equal(*row.TrialEndsAt) {
		t.Fatalf("fcd = %v, want the trial end %v", cf.Created[0].FirstChargeTime, row.TrialEndsAt)
	}
	if row, _ = db.BillingRowByAccount(bctx, a.ID); row.Status != store.BillingTrial {
		t.Fatalf("status = %s, want trial untouched", row.Status)
	}
}

func TestSubscribeSupersede(t *testing.T) {
	s, db := billingService(t)
	cf := s.Cashfree.(*cashfree.Fake)
	pro := syncedPro(t, db)
	a := verified(t, db, "a@test")
	old := "pp-" + a.ID + "-old"
	stale := time.Now().Add(-2 * time.Minute)
	storetest.BillingRow(t, db, store.BillingRow{AccountID: a.ID, PlanID: pro.ID, Status: store.BillingEnded,
		PendingSubscriptionID: &old, PendingStartedAt: &stale})

	if _, err := s.Subscribe(bctx, a, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111"}); err != nil {
		t.Fatal(err)
	}
	if len(cf.Cancelled) != 1 || cf.Cancelled[0] != old {
		t.Fatalf("cancelled = %v", cf.Cancelled)
	}
	row, _ := db.BillingRowByAccount(bctx, a.ID)
	if row.PendingSubscriptionID == nil || *row.PendingSubscriptionID == old {
		t.Fatalf("row = %+v", row)
	}

	// a cancel that fails keeps the old mandate on the retry list
	failed := *row.PendingSubscriptionID
	if _, err := db.Pool.Exec(bctx,
		`UPDATE billing_subscriptions SET pending_started_at = now() - interval '2 minutes' WHERE account_id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	cf.CancelErr = errors.New("cashfree is down")
	if _, err := s.Subscribe(bctx, a, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111"}); err != nil {
		t.Fatal(err)
	}
	row, _ = db.BillingRowByAccount(bctx, a.ID)
	if !slices.Contains(row.CancelRetryIDs, failed) {
		t.Fatalf("retry list = %v", row.CancelRetryIDs)
	}
}

func TestSubscribeFailureCleansUp(t *testing.T) {
	s, db := billingService(t)
	cf := s.Cashfree.(*cashfree.Fake)
	cf.Err = errors.New("cashfree is down")
	pro := syncedPro(t, db)
	a := verified(t, db, "a@test")

	if _, err := s.Subscribe(bctx, a, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111"}); err == nil {
		t.Fatal("a failed create must fail")
	}
	if _, err := db.BillingRowByAccount(bctx, a.ID); !errors.Is(err, store.ErrNoRow) {
		t.Fatalf("the fresh row survived a failed create: %v", err)
	}

	// an existing row only loses its pending columns
	b := verified(t, db, "b@test")
	if err := s.StartTrial(bctx, b, pro.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Subscribe(bctx, b, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111"}); err == nil {
		t.Fatal("a failed create must fail")
	}
	row, _ := db.BillingRowByAccount(bctx, b.ID)
	if row.Status != store.BillingTrial || row.PendingSubscriptionID != nil {
		t.Fatalf("row after a failed create = %+v", row)
	}
}

func TestSubscribeEligibility(t *testing.T) {
	s, db := billingService(t)
	pro := syncedPro(t, db)
	future := time.Now().Add(24 * time.Hour)
	for i, tc := range []struct {
		row     *store.BillingRow
		replace bool
		want    Kind
	}{
		{nil, false, 0},
		{&store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &future}, false, 0},
		{&store.BillingRow{Status: store.BillingEnded}, false, 0},
		{&store.BillingRow{Status: store.BillingCanceled, CurrentPeriodEnd: &future}, false, 0},
		{&store.BillingRow{Status: store.BillingExpired}, false, 0},
		{&store.BillingRow{Status: store.BillingPastDue, CurrentPeriodEnd: &future}, false, 0},
		{&store.BillingRow{Status: store.BillingActive}, false, Conflict},
		{&store.BillingRow{Status: store.BillingActive}, true, 0},
		{&store.BillingRow{Status: store.BillingGranted}, false, Conflict},
		{&store.BillingRow{Status: store.BillingRevoked}, false, Conflict},
		{&store.BillingRow{Status: store.BillingPaused}, false, Conflict},
	} {
		a := verified(t, db, fmt.Sprintf("s%d@test", i))
		if tc.row != nil {
			row := *tc.row
			row.AccountID, row.PlanID = a.ID, pro.ID
			if row.Status == store.BillingActive {
				live := fmt.Sprintf("pp-live-%d", i)
				row.SubscriptionID = &live
			}
			storetest.BillingRow(t, db, row)
		}
		_, err := s.Subscribe(bctx, a, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111", Intent: intentOf(tc.replace)})
		if kindOf(err) != tc.want {
			t.Fatalf("case %d (%s): err = %v, want kind %d", i, statusOf(tc.row), err, tc.want)
		}
	}
}

func intentOf(replace bool) string {
	if replace {
		return "replace"
	}
	return ""
}

func statusOf(row *store.BillingRow) string {
	if row == nil {
		return "none"
	}
	return row.Status
}

func TestSubscribeValidation(t *testing.T) {
	s, db := billingService(t)
	pro := syncedPro(t, db)
	free, _ := db.PlanBySlug(bctx, "free")
	unsynced, _, err := db.SavePlan(bctx, store.Plan{Slug: "unsynced", Name: "U", IsPublic: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(bctx, `UPDATE plans SET price_cents = 500 WHERE id = $1`, unsynced.ID); err != nil {
		t.Fatal(err)
	}
	a := verified(t, db, "a@test")

	for i, tc := range []struct {
		in   SubscribeInput
		want Kind
	}{
		{SubscribeInput{PlanID: pro.ID}, Invalid},
		{SubscribeInput{PlanID: pro.ID, Phone: "call me"}, Invalid},
		{SubscribeInput{PlanID: pro.ID, Phone: "123"}, Invalid},
		{SubscribeInput{PlanID: free.ID, Phone: "+15550001111"}, Invalid},
		{SubscribeInput{PlanID: unsynced.ID, Phone: "+15550001111"}, Invalid},
		{SubscribeInput{Phone: "+15550001111"}, NotFound},
	} {
		if _, err := s.Subscribe(bctx, a, tc.in); kindOf(err) != tc.want {
			t.Fatalf("case %d: err = %v, want kind %d", i, err, tc.want)
		}
	}

	s.Cfg.BillingOn = false
	if _, err := s.Subscribe(bctx, a, SubscribeInput{PlanID: pro.ID, Phone: "+15550001111"}); kindOf(err) != NotFound {
		t.Fatalf("billing off = %v", err)
	}
}

func TestCancelCheckout(t *testing.T) {
	s, db := billingService(t)
	cf := s.Cashfree.(*cashfree.Fake)
	pro := syncedPro(t, db)
	future := time.Now().Add(24 * time.Hour)

	// a pending checkout is cancelled and cleared
	a := verified(t, db, "a@test")
	pending := "pp-" + a.ID + "-1"
	storetest.BillingRow(t, db, store.BillingRow{AccountID: a.ID, PlanID: pro.ID, Status: store.BillingPending,
		PendingSubscriptionID: &pending, PendingPlanID: &pro.ID})
	if err := s.CancelCheckout(bctx, a); err != nil {
		t.Fatal(err)
	}
	if len(cf.Cancelled) != 1 || cf.Cancelled[0] != pending {
		t.Fatalf("cancelled = %v", cf.Cancelled)
	}
	if _, err := db.BillingRowByAccount(bctx, a.ID); !errors.Is(err, store.ErrNoRow) {
		t.Fatalf("the fresh row survived: %v", err)
	}

	// a row with a life of its own only loses the pending columns
	b := verified(t, db, "b@test")
	pending = "pp-" + b.ID + "-1"
	storetest.BillingRow(t, db, store.BillingRow{AccountID: b.ID, PlanID: pro.ID, Status: store.BillingTrial,
		TrialEndsAt: &future, PendingSubscriptionID: &pending, PendingPlanID: &pro.ID})
	if err := s.CancelCheckout(bctx, b); err != nil {
		t.Fatal(err)
	}
	row, _ := db.BillingRowByAccount(bctx, b.ID)
	if row.Status != store.BillingTrial || row.PendingSubscriptionID != nil {
		t.Fatalf("row after cancel = %+v", row)
	}

	// a cancel Cashfree refuses keeps the checkout and queues the retry
	c := verified(t, db, "c@test")
	pending = "pp-" + c.ID + "-1"
	storetest.BillingRow(t, db, store.BillingRow{AccountID: c.ID, PlanID: pro.ID, Status: store.BillingTrial,
		TrialEndsAt: &future, PendingSubscriptionID: &pending, PendingPlanID: &pro.ID})
	cf.CancelErr = errors.New("cashfree is down")
	if err := s.CancelCheckout(bctx, c); kindOf(err) != Conflict {
		t.Fatalf("failed cancel = %v", err)
	}
	row, _ = db.BillingRowByAccount(bctx, c.ID)
	if row.PendingSubscriptionID == nil || !slices.Contains(row.CancelRetryIDs, pending) {
		t.Fatalf("row after a failed cancel = %+v", row)
	}

	// nothing in flight: an idempotent no-op
	if err := s.CancelCheckout(bctx, b); err != nil {
		t.Fatalf("nothing pending = %v", err)
	}
	s.Cfg.BillingOn = false
	if err := s.CancelCheckout(bctx, b); kindOf(err) != NotFound {
		t.Fatalf("billing off = %v", err)
	}
}

func TestSyncPlan(t *testing.T) {
	s, db := billingService(t)
	cf := s.Cashfree.(*cashfree.Fake)
	plan, _, err := db.SavePlan(bctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, MaxSites: 3})
	if err != nil {
		t.Fatal(err)
	}
	next := 500

	// unpriced: refused
	if _, err := s.SyncPlan(bctx, plan.ID); kindOf(err) != Invalid {
		t.Fatalf("sync without a price = %v", err)
	}

	// first sync: version 1
	if _, _, err := db.SavePlan(bctx, store.Plan{ID: plan.ID, Slug: "pro", Name: "Pro", IsPublic: true, MaxSites: 3, PriceCents: &next}); err != nil {
		t.Fatal(err)
	}
	saved, err := s.SyncPlan(bctx, plan.ID)
	if err != nil || !saved.Synced() || saved.CashfreePlanID == nil || *saved.CashfreePlanID != "pp-plan-pro-500-1" {
		t.Fatalf("first sync = %+v %v", saved, err)
	}
	if len(cf.Plans) != 1 || cf.Plans[0] != "pp-plan-pro-500-1" {
		t.Fatalf("cashfree plans = %v", cf.Plans)
	}

	// a price edit unsyncs; the next sync mints the next version
	raised := 600
	saved, _, err = db.SavePlan(bctx, store.Plan{ID: plan.ID, Slug: "pro", Name: "Pro", IsPublic: true, MaxSites: 3, PriceCents: &raised})
	if err != nil || saved.Synced() {
		t.Fatalf("price edit = %+v %v", saved, err)
	}
	saved, err = s.SyncPlan(bctx, plan.ID)
	if err != nil || saved.CashfreePlanID == nil || *saved.CashfreePlanID != "pp-plan-pro-600-2" {
		t.Fatalf("re-sync = %+v %v", saved, err)
	}

	// a failed cashfree call fails the sync
	cf.Err = errors.New("cashfree is down")
	if _, err := s.SyncPlan(bctx, plan.ID); err == nil {
		t.Fatal("a failed create must fail")
	}
	s.Cfg.BillingOn = false
	if _, err := s.SyncPlan(bctx, plan.ID); kindOf(err) != NotFound {
		t.Fatalf("billing off = %v", err)
	}
}
