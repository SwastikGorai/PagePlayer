package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SwastikGorai/PagePlayer/internal/store"
	"github.com/SwastikGorai/PagePlayer/internal/store/storetest"
)

func account(t *testing.T, db *store.DB, email string) store.Account {
	t.Helper()
	a, err := db.CreateAccount(ctx, email, "hash", store.AccountActive)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func accountSite(t *testing.T, db *store.DB, accountID, slug string) store.Site {
	t.Helper()
	s, err := db.CreateSite(ctx, store.Site{
		Slug: slug, Name: slug, SiteKey: "pk_" + slug, SecretHash: "hash-" + slug,
		Domains: []string{"127.0.0.1"}, Engine: "fake", Speed: 1, AccountID: &accountID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func cents(n int) *int { return &n }

func insertRow(t *testing.T, db *store.DB, r store.BillingRow) store.BillingRow {
	t.Helper()
	rows, _ := db.Pool.Query(ctx, `
		INSERT INTO billing_subscriptions (account_id, plan_id, fallback_plan_id, subscription_id,
			pending_subscription_id, pending_plan_id, status, trial_ends_at, current_period_end,
			provisional_until, mandate_charged_at, price_cents, cancel_retry_ids)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, '{}') RETURNING *`,
		r.AccountID, r.PlanID, r.FallbackPlanID, r.SubscriptionID, r.PendingSubscriptionID,
		r.PendingPlanID, r.Status, r.TrialEndsAt, r.CurrentPeriodEnd, r.ProvisionalUntil,
		r.MandateChargedAt, r.PriceCents)
	saved, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[store.BillingRow])
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestBeginTrialWithoutRow(t *testing.T) {
	db, _ := storetest.Open(t)
	free, _ := db.PlanBySlug(ctx, "free")
	pro, _, err := db.SavePlan(ctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(500)})
	if err != nil {
		t.Fatal(err)
	}
	a := account(t, db, "a@test")

	ends := time.Now().Add(7 * 24 * time.Hour)
	row, err := db.BeginBillingTrial(ctx, a.ID, pro.ID, free.ID, ends, "")
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != store.BillingTrial || row.TrialEndsAt == nil || row.FallbackPlanID == nil || *row.FallbackPlanID != free.ID {
		t.Fatalf("trial row = %+v", row)
	}
	got, _ := db.AccountByID(ctx, a.ID)
	if got.PlanID != pro.ID {
		t.Fatalf("account plan = %s, want the paid plan", got.PlanID)
	}

	if _, err := db.BeginBillingTrial(ctx, a.ID, pro.ID, free.ID, ends, ""); !errors.Is(err, store.ErrBillingNotEligible) {
		t.Fatalf("second trial = %v", err)
	}
}

func TestBeginTrialConvertsAbandonedCheckout(t *testing.T) {
	db, _ := storetest.Open(t)
	free, _ := db.PlanBySlug(ctx, "free")
	pro, _, err := db.SavePlan(ctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(500)})
	if err != nil {
		t.Fatal(err)
	}
	a := account(t, db, "a@test")
	pending := "pp-" + a.ID + "-1"
	insertRow(t, db, store.BillingRow{
		AccountID: a.ID, PlanID: pro.ID, Status: store.BillingPending,
		PendingSubscriptionID: &pending, PendingPlanID: &pro.ID, PendingPriceCents: cents(500),
	})

	saved, err := db.BeginBillingTrial(ctx, a.ID, pro.ID, free.ID, time.Now().Add(7*24*time.Hour), pending)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != store.BillingTrial || saved.PendingSubscriptionID != nil || saved.PendingPlanID != nil ||
		saved.PendingPriceCents != nil || saved.PendingPhone != nil || saved.PendingFCD != nil {
		t.Fatalf("converted row = %+v", saved)
	}
	if len(saved.CancelRetryIDs) != 1 || saved.CancelRetryIDs[0] != pending {
		t.Fatalf("retry list = %v", saved.CancelRetryIDs)
	}
}

func TestBeginTrialEligibilityMatrix(t *testing.T) {
	db, _ := storetest.Open(t)
	free, _ := db.PlanBySlug(ctx, "free")
	pro, _, err := db.SavePlan(ctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(500)})
	if err != nil {
		t.Fatal(err)
	}
	ends := time.Now().Add(24 * time.Hour)
	live := "pp-live-1"
	for i, r := range []store.BillingRow{
		{Status: store.BillingGranted, PlanID: pro.ID},
		{Status: store.BillingRevoked, PlanID: pro.ID},
		{Status: store.BillingTrial, PlanID: pro.ID, TrialEndsAt: &ends},
		{Status: store.BillingActive, PlanID: pro.ID},
		{Status: store.BillingPaused, PlanID: pro.ID},
		{Status: store.BillingPastDue, PlanID: pro.ID},
		{Status: store.BillingCanceled, PlanID: pro.ID},
		{Status: store.BillingExpired, PlanID: pro.ID},
		{Status: store.BillingEnded, PlanID: pro.ID},
		{Status: store.BillingPending, PlanID: pro.ID, SubscriptionID: &live},
		{Status: store.BillingPending, PlanID: pro.ID, MandateChargedAt: &ends},
		{Status: store.BillingPending, PlanID: pro.ID, CurrentPeriodEnd: &ends},
	} {
		a := account(t, db, fmt.Sprintf("a%d@test", i))
		before := insertRow(t, db, store.BillingRow{AccountID: a.ID, PlanID: r.PlanID, Status: r.Status,
			SubscriptionID: r.SubscriptionID, MandateChargedAt: r.MandateChargedAt,
			CurrentPeriodEnd: r.CurrentPeriodEnd, TrialEndsAt: r.TrialEndsAt})
		if _, err := db.BeginBillingTrial(ctx, a.ID, pro.ID, free.ID, ends, ""); !errors.Is(err, store.ErrBillingNotEligible) {
			t.Fatalf("status %s: trial = %v, want rejection", r.Status, err)
		}
		after, _ := db.BillingRowByAccount(ctx, a.ID)
		if after.Status != before.Status || !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("status %s: rejected trial still changed the row: %+v", r.Status, after)
		}
	}
}

func TestBillingSubscriptionIdsAreUnique(t *testing.T) {
	db, _ := storetest.Open(t)
	pro, _, err := db.SavePlan(ctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(500)})
	if err != nil {
		t.Fatal(err)
	}
	a, b := account(t, db, "a@test"), account(t, db, "b@test")
	live := "pp-live-1"
	insertRow(t, db, store.BillingRow{AccountID: a.ID, PlanID: pro.ID, Status: store.BillingActive, SubscriptionID: &live})
	if _, err := db.Pool.Exec(ctx, `
		INSERT INTO billing_subscriptions (account_id, plan_id, status, subscription_id)
		VALUES ($1, $2, 'active', $3)`, b.ID, pro.ID, live); err == nil {
		t.Fatal("a live subscription id can be shared by two rows")
	}
}

func TestBillingAlertLifecycle(t *testing.T) {
	db, _ := storetest.Open(t)
	pro, _, err := db.SavePlan(ctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(500)})
	if err != nil {
		t.Fatal(err)
	}
	a := account(t, db, "a@test")
	live := "pp-live-1"
	insertRow(t, db, store.BillingRow{AccountID: a.ID, PlanID: pro.ID, Status: store.BillingActive, SubscriptionID: &live})

	payment := "pay_1"
	alert, err := db.InsertBillingAlert(ctx, store.BillingAlert{
		Kind: "double_charge", AccountID: &a.ID, SubscriptionID: &live, PaymentID: &payment, AmountCents: cents(500),
	})
	if err != nil || alert.ID == 0 || alert.ResolvedAt != nil {
		t.Fatalf("alert = %+v, %v", alert, err)
	}
	open, err := db.OpenBillingAlerts(ctx)
	if err != nil || len(open) != 1 || open[0].Kind != "double_charge" {
		t.Fatalf("open alerts = %v, %v", open, err)
	}

	if err := db.DeleteAccount(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	open, _ = db.OpenBillingAlerts(ctx)
	if len(open) != 1 {
		t.Fatalf("alert died with the account: %v", open)
	}
	if err := db.ResolveBillingAlert(ctx, open[0].ID); err != nil {
		t.Fatal(err)
	}
	if open, _ = db.OpenBillingAlerts(ctx); len(open) != 0 {
		t.Fatalf("resolved alert still open: %v", open)
	}
}

func TestLazyGuardTruthTable(t *testing.T) {
	now := time.Now()
	future, past := now.Add(24*time.Hour), now.Add(-72*time.Hour)
	soon := now.Add(-47 * time.Hour)        // inside the 48h buffer
	recent := now.Add(-49 * time.Hour)      // outside it
	withinGrace := now.Add(-71 * time.Hour) // inside the 72h grace
	pastGrace := now.Add(-73 * time.Hour)   // outside it

	cases := []struct {
		name          string
		plan          string
		fallback      string
		row           *store.BillingRow
		grace         time.Duration
		priceFallback bool
		want          string
	}{
		{"unpriced plan stays", "beta", "", nil, 0, false, "beta"},
		{"priced plan without a row falls back", "pro", "", nil, 0, false, "free"},
		{"granted keeps the priced plan", "pro", "", &store.BillingRow{Status: store.BillingGranted}, 0, false, "pro"},
		{"revoked falls back", "pro", "", &store.BillingRow{Status: store.BillingRevoked}, 0, false, "free"},
		{"running trial keeps the priced plan", "pro", "", &store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &future}, 0, false, "pro"},
		{"lapsed trial falls back", "pro", "", &store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &past}, 0, false, "free"},
		{"lapsed trial falls back to its own fallback", "pro", "beta", &store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &past}, 0, false, "beta"},
		{"lapsed trial ignores a fallback that gained a price", "pro", "beta", &store.BillingRow{Status: store.BillingTrial, TrialEndsAt: &past}, 0, true, "free"},
		{"active with a truthful period keeps it", "pro", "", &store.BillingRow{Status: store.BillingActive, CurrentPeriodEnd: &future}, 0, false, "pro"},
		{"active inside the buffer keeps it", "pro", "", &store.BillingRow{Status: store.BillingActive, CurrentPeriodEnd: &soon}, 0, false, "pro"},
		{"active past the buffer falls back", "pro", "", &store.BillingRow{Status: store.BillingActive, CurrentPeriodEnd: &recent}, 0, false, "free"},
		{"active never charged falls back", "pro", "", &store.BillingRow{Status: store.BillingActive}, 0, false, "free"},
		{"active on the provisional window keeps it", "pro", "", &store.BillingRow{Status: store.BillingActive, ProvisionalUntil: &future}, 0, false, "pro"},
		{"active with the period past but provisional live keeps it", "pro", "", &store.BillingRow{Status: store.BillingActive, CurrentPeriodEnd: &recent, ProvisionalUntil: &future}, 0, false, "pro"},
		{"paused with a period keeps it", "pro", "", &store.BillingRow{Status: store.BillingPaused, CurrentPeriodEnd: &future}, 0, false, "pro"},
		{"paused never charged falls back", "pro", "", &store.BillingRow{Status: store.BillingPaused}, 0, false, "free"},
		{"canceled inside the buffer keeps it", "pro", "", &store.BillingRow{Status: store.BillingCanceled, CurrentPeriodEnd: &soon}, 0, false, "pro"},
		{"canceled past the buffer falls back", "pro", "", &store.BillingRow{Status: store.BillingCanceled, CurrentPeriodEnd: &recent}, 0, false, "free"},
		{"expired inside the buffer keeps it", "pro", "", &store.BillingRow{Status: store.BillingExpired, CurrentPeriodEnd: &soon}, 0, false, "pro"},
		{"past_due inside the grace keeps it", "pro", "", &store.BillingRow{Status: store.BillingPastDue, CurrentPeriodEnd: &withinGrace}, 0, false, "pro"},
		{"past_due past the grace falls back", "pro", "", &store.BillingRow{Status: store.BillingPastDue, CurrentPeriodEnd: &pastGrace}, 0, false, "free"},
		{"past_due honors a longer configured grace", "pro", "", &store.BillingRow{Status: store.BillingPastDue, CurrentPeriodEnd: &pastGrace}, 96 * time.Hour, false, "pro"},
		{"a checkout in flight grants nothing", "pro", "", &store.BillingRow{Status: store.BillingPending}, 0, false, "free"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, _ := storetest.Open(t)
			free, _ := db.PlanBySlug(ctx, "free")
			pro, _, err := db.SavePlan(ctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(500),
				CharsPerMonth: 2_000_000, MaxNewPostsPerDay: 100, Engines: []string{"kokoro", "chatterbox"}})
			if err != nil {
				t.Fatal(err)
			}
			beta, _, err := db.SavePlan(ctx, store.Plan{Slug: "beta", Name: "Beta", CharsPerMonth: 400_000})
			if err != nil {
				t.Fatal(err)
			}
			if tc.priceFallback {
				if _, _, err := db.SavePlan(ctx, store.Plan{ID: beta.ID, Slug: "beta", Name: "Beta", CharsPerMonth: 400_000, PriceCents: cents(500)}); err != nil {
					t.Fatal(err)
				}
			}
			plans := map[string]string{"free": free.ID, "pro": pro.ID, "beta": beta.ID}
			a := account(t, db, "a@test")
			site := accountSite(t, db, a.ID, "a-site")
			if err := db.UpdateAccount(ctx, a.ID, plans[tc.plan], store.AccountActive); err != nil {
				t.Fatal(err)
			}
			if tc.row != nil {
				row := *tc.row
				var fallback *string
				if tc.fallback != "" {
					id := plans[tc.fallback]
					fallback = &id
				}
				row.AccountID, row.PlanID, row.FallbackPlanID = a.ID, plans["pro"], fallback
				insertRow(t, db, row)
			}
			limits, err := db.Limits(ctx, site.ID, tc.grace)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]int64{"free": 200_000, "pro": 2_000_000, "beta": 400_000}[tc.want]
			if limits.CharsPerMonth != want {
				t.Fatalf("chars = %d, want plan %s", limits.CharsPerMonth, tc.want)
			}
			plan, err := db.EffectivePlan(ctx, a.ID, tc.grace)
			if err != nil || plan.Slug != tc.want {
				t.Fatalf("effective plan = %s, %v; want %s", plan.Slug, err, tc.want)
			}
		})
	}
}

func TestPlanPricingRules(t *testing.T) {
	db, _ := storetest.Open(t)
	free, _ := db.PlanBySlug(ctx, "free")

	if _, _, err := db.SavePlan(ctx, store.Plan{ID: free.ID, Slug: "free", Name: "Free", PriceCents: cents(500), IsDefault: true}); !errors.Is(err, store.ErrDefaultPriced) {
		t.Fatalf("pricing the default = %v", err)
	}

	pro, _, err := db.SavePlan(ctx, store.Plan{Slug: "pro", Name: "Pro", IsPublic: true})
	if err != nil {
		t.Fatal(err)
	}
	a, b, other := account(t, db, "a@test"), account(t, db, "b@test"), account(t, db, "c@test")
	for _, acc := range []store.Account{a, b} {
		if err := db.UpdateAccount(ctx, acc.ID, pro.ID, store.AccountActive); err != nil {
			t.Fatal(err)
		}
	}
	saved, n, err := db.SavePlan(ctx, store.Plan{ID: pro.ID, Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(500)})
	if err != nil || n != 2 {
		t.Fatalf("first price = %d grandfathered, %v", n, err)
	}
	for _, acc := range []store.Account{a, b} {
		row, err := db.BillingRowByAccount(ctx, acc.ID)
		if err != nil || row.Status != store.BillingGranted || row.PlanID != pro.ID {
			t.Fatalf("grandfathered row for %s = %+v, %v", acc.Email, row, err)
		}
	}
	if _, err := db.BillingRowByAccount(ctx, other.ID); !errors.Is(err, store.ErrNoRow) {
		t.Fatalf("an account on another plan got a row: %v", err)
	}
	if saved.PriceCents == nil || *saved.PriceCents != 500 || saved.CashfreePlanID != nil {
		t.Fatalf("saved plan = %+v", saved)
	}

	cfID := "pp-plan-pro-500-1"
	if _, err := db.Pool.Exec(ctx, `
		UPDATE plans SET cashfree_plan_id = $1, cashfree_plan_price_cents = $2 WHERE id = $3`,
		cfID, 500, pro.ID); err != nil {
		t.Fatal(err)
	}
	saved, _, err = db.SavePlan(ctx, store.Plan{ID: pro.ID, Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(500)})
	if err != nil || saved.CashfreePlanID == nil || *saved.CashfreePlanID != cfID {
		t.Fatalf("same price lost the sync: %+v, %v", saved, err)
	}
	saved, _, err = db.SavePlan(ctx, store.Plan{ID: pro.ID, Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(600)})
	if err != nil || saved.CashfreePlanID != nil || saved.CashfreePlanPriceCents != nil {
		t.Fatalf("price edit kept the sync: %+v, %v", saved, err)
	}

	trialer, pending := account(t, db, "d@test"), account(t, db, "e@test")
	insertRow(t, db, store.BillingRow{AccountID: trialer.ID, PlanID: pro.ID, Status: store.BillingTrial})
	if _, _, err := db.SavePlan(ctx, store.Plan{ID: pro.ID, Slug: "pro", Name: "Pro", IsPublic: true}); !errors.Is(err, store.ErrPlanInUse) {
		t.Fatalf("unpricing with a trial row = %v", err)
	}
	insertRow(t, db, store.BillingRow{AccountID: pending.ID, PlanID: free.ID, Status: store.BillingPending, PendingPlanID: &pro.ID})
	if _, _, err := db.SavePlan(ctx, store.Plan{ID: pro.ID, Slug: "pro", Name: "Pro", IsPublic: true}); !errors.Is(err, store.ErrPlanInUse) {
		t.Fatalf("unpricing with a pending checkout = %v", err)
	}
	db.Pool.Exec(ctx, `DELETE FROM billing_subscriptions WHERE account_id = $1`, trialer.ID)

	if _, _, err := db.SavePlan(ctx, store.Plan{ID: pro.ID, Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(600), IsDefault: true}); !errors.Is(err, store.ErrDefaultPriced) {
		t.Fatalf("a priced plan became the default: %v", err)
	}

	db.Pool.Exec(ctx, `DELETE FROM billing_subscriptions WHERE account_id = $1`, pending.ID)
	if saved, _, err := db.SavePlan(ctx, store.Plan{ID: pro.ID, Slug: "pro", Name: "Pro", IsPublic: true, PriceCents: cents(600)}); err != nil || saved.Synced() {
		t.Fatalf("unprice with only granted rows = %+v, %v", saved, err)
	}
}

func TestBeginBillingTrialRace(t *testing.T) {
	db, _ := storetest.Open(t)
	a := account(t, db, "race@test")
	free, _ := db.PlanBySlug(ctx, "free")

	const n = 4
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			_, err := db.BeginBillingTrial(ctx, a.ID, free.ID, free.ID, time.Now().Add(24*time.Hour), "")
			errs <- err
		}()
	}
	won := 0
	for i := 0; i < n; i++ {
		if err := <-errs; err == nil {
			won++
		} else if !errors.Is(err, store.ErrBillingNotEligible) {
			t.Fatalf("racing start = %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("winners = %d", won)
	}
	row, err := db.BillingRowByAccount(ctx, a.ID)
	if err != nil || row.Status != store.BillingTrial {
		t.Fatalf("row = %+v, %v", row, err)
	}
}
