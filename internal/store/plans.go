package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type Plan struct {
	ID                     string    `db:"id" json:"id"`
	Slug                   string    `db:"slug" json:"slug"`
	Name                   string    `db:"name" json:"name"`
	Description            string    `db:"description" json:"description"`
	PriceLabel             string    `db:"price_label" json:"price_label"`
	PriceCents             *int      `db:"price_cents" json:"price_cents"`
	CashfreePlanID         *string   `db:"cashfree_plan_id" json:"cashfree_plan_id"`
	CashfreePlanPriceCents *int      `db:"cashfree_plan_price_cents" json:"cashfree_plan_price_cents"`
	MaxSites               int       `db:"max_sites" json:"max_sites"`
	CharsPerMonth          int64     `db:"chars_per_month" json:"chars_per_month"`
	MaxNewPostsPerDay      int       `db:"max_new_posts_per_day" json:"max_new_posts_per_day"`
	Engines                []string  `db:"engines" json:"engines"`
	IsDefault              bool      `db:"is_default" json:"is_default"`
	IsPublic               bool      `db:"is_public" json:"is_public"`
	Sort                   int       `db:"sort" json:"sort"`
	CreatedAt              time.Time `db:"created_at" json:"created_at"`
}

func allows(engines []string, engine string) bool {
	return len(engines) == 0 || slices.Contains(engines, engine)
}

func (p Plan) Allows(engine string) bool { return allows(p.Engines, engine) }

type Limits struct {
	AccountID      *string  `db:"account_id"`
	AccountActive  bool     `db:"account_active"`
	CharsPerMonth  int64    `db:"chars_per_month"`
	CharsThisMonth int64    `db:"chars_this_month"`
	NewPostsPerDay int      `db:"new_posts_per_day"`
	Engines        []string `db:"engines"`
}

func (l Limits) Allows(engine string) bool { return allows(l.Engines, engine) }

type AccountRow struct {
	Account
	PlanSlug       string `db:"plan_slug" json:"plan_slug"`
	SiteCount      int    `db:"site_count" json:"site_count"`
	CharsThisMonth int64  `db:"chars_this_month" json:"chars_this_month"`
	StoredBytes    int64  `db:"stored_bytes" json:"stored_bytes"`
}

const (
	monthUsage = `COALESCE((SELECT sum(u.chars) FROM account_usage u
		WHERE u.account_id = a.id AND u.day >= date_trunc('month', current_date)), 0)::bigint`
	accountRows = `SELECT a.*, p.slug AS plan_slug,
		(SELECT count(*) FROM sites s WHERE s.account_id = a.id)::int AS site_count,
		` + monthUsage + ` AS chars_this_month,
		(COALESCE((SELECT sum(r.audio_bytes) FROM revisions r JOIN sites s ON s.id = r.site_id WHERE s.account_id = a.id), 0)
			+ COALESCE((SELECT sum(g.bytes) FROM segments g JOIN sites s ON s.id = g.site_id WHERE s.account_id = a.id), 0))::bigint AS stored_bytes
		FROM accounts a JOIN plans p ON p.id = a.plan_id `
)

// BillingPeriodBuffer is how long access outlasts the displayed period end,
// so a missed webhook never cuts a paying customer off.
const BillingPeriodBuffer = 48 * time.Hour

// DefaultBillingGrace is the past-due window the guard uses when BillingGrace
// is unset; the service derives the displayed status from the same constants.
const DefaultBillingGrace = 72 * time.Hour

// The §7 lazy guard: an account keeps its priced plan while the billing row
// grants access; otherwise it falls back to the plan the trial started from
// (when that stayed unpriced) or the default plan.
const billingGuard = `CASE
		WHEN a.id IS NULL THEN NULL
		WHEN cur.price_cents IS NULL OR b.status IS NOT NULL AND (
			b.status = 'granted'
			OR (b.status = 'trial' AND b.trial_ends_at >= now())
			OR (b.status = 'active' AND GREATEST(b.current_period_end, b.provisional_until) >= now() - $1 * interval '1 second')
			OR (b.status IN ('paused', 'canceled', 'expired') AND b.current_period_end >= now() - $1 * interval '1 second')
			OR (b.status = 'past_due' AND b.current_period_end >= now() - $2 * interval '1 second')
		) THEN cur.id
		ELSE COALESCE(fb.id, dp.id)
	END`

func intervalSeconds(d time.Duration) float64 { return d.Seconds() }

func billingGrace(g time.Duration) time.Duration {
	if g <= 0 {
		return DefaultBillingGrace
	}
	return g
}

func (db *DB) Limits(ctx context.Context, siteID string, grace time.Duration) (Limits, error) {
	return one[Limits](ctx, db, `
		SELECT s.account_id, COALESCE(a.status = 'active', true) AS account_active,
			COALESCE(p.chars_per_month, 0) AS chars_per_month, `+monthUsage+` AS chars_this_month,
			COALESCE(p.max_new_posts_per_day, s.max_new_posts_per_day) AS new_posts_per_day,
			COALESCE(p.engines, '{}') AS engines
		FROM sites s
		LEFT JOIN accounts a ON a.id = s.account_id
		LEFT JOIN plans cur ON cur.id = a.plan_id
		LEFT JOIN billing_subscriptions b ON b.account_id = a.id
		LEFT JOIN plans fb ON fb.id = b.fallback_plan_id AND fb.price_cents IS NULL
		LEFT JOIN plans dp ON dp.is_default
		LEFT JOIN plans p ON p.id = `+billingGuard+`
		WHERE s.id = $3`, intervalSeconds(BillingPeriodBuffer), intervalSeconds(billingGrace(grace)), siteID)
}

// EffectivePlan is the plan the guard resolves for an account: the priced plan
// while the billing row grants access, the fallback otherwise.
func (db *DB) EffectivePlan(ctx context.Context, accountID string, grace time.Duration) (Plan, error) {
	return one[Plan](ctx, db, `
		SELECT p.* FROM accounts a
		LEFT JOIN plans cur ON cur.id = a.plan_id
		LEFT JOIN billing_subscriptions b ON b.account_id = a.id
		LEFT JOIN plans fb ON fb.id = b.fallback_plan_id AND fb.price_cents IS NULL
		LEFT JOIN plans dp ON dp.is_default
		JOIN plans p ON p.id = `+billingGuard+`
		WHERE a.id = $3`, intervalSeconds(BillingPeriodBuffer), intervalSeconds(billingGrace(grace)), accountID)
}

func (db *DB) ListAccounts(ctx context.Context, status, email string, limit int) ([]AccountRow, error) {
	return many[AccountRow](ctx, db, accountRows+`
		WHERE ($1 = '' OR a.status = $1) AND ($2 = '' OR position(lower($2) in a.email) > 0)
		ORDER BY a.created_at DESC LIMIT $3`, status, email, limit)
}

type JobCount struct {
	Engine string `db:"engine" json:"engine"`
	Status string `db:"status" json:"status"`
	Count  int    `db:"count" json:"count"`
}

type Overview struct {
	Accounts       map[string]int `json:"accounts"`
	Sites          int            `json:"sites"`
	Jobs           []JobCount     `json:"jobs"`
	CharsToday     int64          `json:"chars_today"`
	CharsThisMonth int64          `json:"chars_this_month"`
}

func (db *DB) Overview(ctx context.Context) (Overview, error) {
	o := Overview{Accounts: map[string]int{AccountPending: 0, AccountActive: 0, AccountSuspended: 0}}
	rows, _ := db.Pool.Query(ctx, `SELECT status, count(*)::int FROM accounts GROUP BY status`)
	var status string
	var count int
	if _, err := pgx.ForEachRow(rows, []any{&status, &count}, func() error {
		o.Accounts[status] = count
		return nil
	}); err != nil {
		return o, err
	}
	var err error
	if o.Jobs, err = many[JobCount](ctx, db, `
		SELECT engine, status, count(*)::int AS count FROM jobs
		WHERE status IN ('queued', 'running') GROUP BY engine, status ORDER BY engine, status`); err != nil {
		return o, err
	}
	err = db.Pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM sites)::int,
			COALESCE((SELECT sum(chars) FROM usage WHERE day = current_date), 0)::bigint,
			COALESCE((SELECT sum(chars) FROM usage WHERE day >= date_trunc('month', current_date)), 0)::bigint`).
		Scan(&o.Sites, &o.CharsToday, &o.CharsThisMonth)
	return o, err
}

func (db *DB) AccountRowByID(ctx context.Context, id string) (AccountRow, error) {
	return one[AccountRow](ctx, db, accountRows+`WHERE a.id = $1`, id)
}

func (db *DB) UpdateAccount(ctx context.Context, id, planID, status string) error {
	return db.exec(ctx, `UPDATE accounts SET plan_id = $2, status = $3 WHERE id = $1`, id, planID, status)
}

func (db *DB) ListPlans(ctx context.Context, publicOnly bool) ([]Plan, error) {
	return many[Plan](ctx, db, `SELECT * FROM plans WHERE is_public OR NOT $1 ORDER BY sort, created_at`, publicOnly)
}

func (db *DB) PlanByID(ctx context.Context, id string) (Plan, error) {
	return one[Plan](ctx, db, `SELECT * FROM plans WHERE id = $1`, id)
}

func (db *DB) PlanBySlug(ctx context.Context, slug string) (Plan, error) {
	return one[Plan](ctx, db, `SELECT * FROM plans WHERE slug = $1`, slug)
}

func (db *DB) DefaultPlan(ctx context.Context) (Plan, error) {
	return one[Plan](ctx, db, `SELECT * FROM plans WHERE is_default`)
}

// Saves the plan together with the pricing rules: the default plan never
// carries a price; a first price grandfathers every account already on the
// plan with a granted row; a price that changes (or goes away) leaves the
// plan unsynced; unpricing is refused while billing rows reference it.
// Returns the saved plan and the number of grandfathered accounts.
func (db *DB) SavePlan(ctx context.Context, p Plan) (Plan, int, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return Plan{}, 0, err
	}
	defer tx.Rollback(ctx)
	var old Plan
	hadRow := false
	if p.ID != "" {
		rows, _ := tx.Query(ctx, `SELECT * FROM plans WHERE id = $1 FOR UPDATE`, p.ID)
		if old, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Plan]); errors.Is(err, pgx.ErrNoRows) {
			err = nil
		} else if err == nil {
			hadRow = true
		}
		if err != nil {
			return Plan{}, 0, err
		}
	}
	if p.IsDefault && p.PriceCents != nil {
		return Plan{}, 0, ErrDefaultPriced
	}
	firstPrice := hadRow && old.PriceCents == nil && p.PriceCents != nil
	if hadRow && old.PriceCents != nil && p.PriceCents == nil {
		var n int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM billing_subscriptions
			WHERE (plan_id = $1 OR pending_plan_id = $1) AND status <> 'granted'`, p.ID).Scan(&n); err != nil {
			return Plan{}, 0, err
		}
		if n > 0 {
			return Plan{}, 0, ErrPlanInUse
		}
	}
	if hadRow && old.PriceCents != nil && p.PriceCents != nil && *old.PriceCents == *p.PriceCents {
		p.CashfreePlanID, p.CashfreePlanPriceCents = old.CashfreePlanID, old.CashfreePlanPriceCents
	}
	if hadRow && old.PriceCents != nil && p.PriceCents != nil && *old.PriceCents != *p.PriceCents {
		// Unsynced until re-synced. The id stays behind as the version
		// counter, so synced ids are never reused after a price cycle.
		p.CashfreePlanID, p.CashfreePlanPriceCents = old.CashfreePlanID, nil
	}
	if p.PriceCents == nil {
		p.CashfreePlanID, p.CashfreePlanPriceCents = old.CashfreePlanID, nil
	}
	grandfathered := 0
	if firstPrice {
		tag, err := tx.Exec(ctx, `
			INSERT INTO billing_subscriptions (account_id, plan_id, status)
			SELECT a.id, $1, 'granted' FROM accounts a
			WHERE a.plan_id = $1 AND NOT EXISTS (SELECT 1 FROM billing_subscriptions b WHERE b.account_id = a.id)`, p.ID)
		if err != nil {
			return Plan{}, 0, err
		}
		grandfathered = int(tag.RowsAffected())
	}
	if p.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE plans SET is_default = false WHERE is_default AND id::text <> $1`, p.ID); err != nil {
			return Plan{}, 0, err
		}
	}
	rows, _ := tx.Query(ctx, `
		INSERT INTO plans (id, slug, name, description, price_label, max_sites, chars_per_month,
			max_new_posts_per_day, engines, is_default, is_public, sort, price_cents,
			cashfree_plan_id, cashfree_plan_price_cents)
		VALUES (COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, description = EXCLUDED.description,
			price_label = EXCLUDED.price_label, max_sites = EXCLUDED.max_sites,
			chars_per_month = EXCLUDED.chars_per_month, max_new_posts_per_day = EXCLUDED.max_new_posts_per_day,
			engines = EXCLUDED.engines, is_default = EXCLUDED.is_default, is_public = EXCLUDED.is_public,
			sort = EXCLUDED.sort, price_cents = EXCLUDED.price_cents,
			cashfree_plan_id = EXCLUDED.cashfree_plan_id, cashfree_plan_price_cents = EXCLUDED.cashfree_plan_price_cents
		RETURNING *`,
		p.ID, p.Slug, p.Name, p.Description, p.PriceLabel, p.MaxSites, p.CharsPerMonth,
		p.MaxNewPostsPerDay, orEmpty(p.Engines), p.IsDefault, p.IsPublic, p.Sort, p.PriceCents,
		p.CashfreePlanID, p.CashfreePlanPriceCents)
	saved, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Plan])
	if errors.Is(err, pgx.ErrNoRows) {
		return Plan{}, 0, ErrNoRow
	}
	if err != nil {
		return Plan{}, 0, err
	}
	return saved, grandfathered, tx.Commit(ctx)
}
