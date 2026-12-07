package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/mailer"
	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
)

var bctx = context.Background()

func billingService(t *testing.T) (*Service, *store.DB) {
	t.Helper()
	db, _ := storetest.Open(t)
	s := &Service{DB: db, Cfg: Config{
		BillingOn: true, BillingTrial: 7 * 24 * time.Hour, BillingGrace: 72 * time.Hour,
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
	storetest.BillingRow(t, db, store.BillingRow{
		AccountID: a.ID, PlanID: free.ID, Status: store.BillingPending,
		PendingSubscriptionID: &pending, PendingPlanID: &pro.ID, PendingPriceCents: &price,
	})

	if err := s.StartTrial(bctx, a, pro.ID); err != nil {
		t.Fatal(err)
	}
	row, _ := db.BillingRowByAccount(bctx, a.ID)
	if row.Status != store.BillingTrial || row.PendingSubscriptionID != nil {
		t.Fatalf("converted row = %+v", row)
	}
	// no Cashfree client yet: the abandoned mandate joins the retry list
	if len(row.CancelRetryIDs) != 1 || row.CancelRetryIDs[0] != pending {
		t.Fatalf("retry list = %v", row.CancelRetryIDs)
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
