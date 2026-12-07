package storetest

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/SwastikGorai/PagePlayer/internal/store"
)

var unsafe = regexp.MustCompile(`[^a-z0-9]+`)

func Open(t *testing.T) (*store.DB, string) {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	schema := "t_" + strings.Trim(unsafe.ReplaceAllString(strings.ToLower(t.Name()), "_"), "_")
	if len(schema) > 60 {
		schema = schema[:60]
	}
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE; CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return db, u.String()
}

func Site(t *testing.T, db *store.DB, slug string) store.Site {
	t.Helper()
	s, err := db.CreateSite(context.Background(), store.Site{
		Slug: slug, Name: slug, SiteKey: "pk_" + slug, SecretHash: "hash-" + slug,
		Domains: []string{"127.0.0.1"}, Engine: "fake", Speed: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func Account(t *testing.T, db *store.DB, email string) store.Account {
	t.Helper()
	a, err := db.CreateAccount(context.Background(), email, "hash", store.AccountActive)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func BillingRow(t *testing.T, db *store.DB, row store.BillingRow) store.BillingRow {
	t.Helper()
	rows, _ := db.Pool.Query(context.Background(), `
		INSERT INTO billing_subscriptions (account_id, plan_id, fallback_plan_id, subscription_id,
			pending_subscription_id, pending_plan_id, pending_price_cents, pending_phone, pending_fcd,
			pending_started_at, pending_event_at, cancel_retry_ids, price_cents, phone, status,
			trial_ends_at, current_period_end, provisional_until, mandate_charged_at, live_event_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, COALESCE($12, '{}'::text[]), $13, $14, $15, $16, $17, $18, $19, $20) RETURNING *`,
		row.AccountID, row.PlanID, row.FallbackPlanID, row.SubscriptionID, row.PendingSubscriptionID,
		row.PendingPlanID, row.PendingPriceCents, row.PendingPhone, row.PendingFCD, row.PendingStartedAt,
		row.PendingEventAt, row.CancelRetryIDs, row.PriceCents, row.Phone, row.Status,
		row.TrialEndsAt, row.CurrentPeriodEnd, row.ProvisionalUntil, row.MandateChargedAt, row.LiveEventAt)
	saved, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[store.BillingRow])
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

// Fakes the synced state: the plan is priced and purchasable.
func SyncedPlan(t *testing.T, db *store.DB, plan store.Plan, priceCents int) store.Plan {
	t.Helper()
	cfID := "pp-plan-" + plan.Slug + "-" + strconv.Itoa(priceCents) + "-1"
	if _, err := db.Pool.Exec(context.Background(), `
		UPDATE plans SET price_cents = $1, cashfree_plan_id = $2, cashfree_plan_price_cents = $1 WHERE id = $3`,
		priceCents, cfID, plan.ID); err != nil {
		t.Fatal(err)
	}
	saved, err := db.PlanByID(context.Background(), plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}
