package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// granted (operator comp) and revoked (operator cutoff) are terminal.
// A subscribe writes pending columns only, never a status.
const (
	BillingGranted  = "granted"
	BillingTrial    = "trial"
	BillingPending  = "pending_auth"
	BillingActive   = "active"
	BillingPaused   = "paused"
	BillingPastDue  = "past_due"
	BillingCanceled = "canceled"
	BillingExpired  = "expired"
	BillingEnded    = "ended"
	BillingRevoked  = "revoked"
)

var (
	ErrBillingNotEligible = errors.New("store: billing row is not eligible for a trial")
	ErrDefaultPriced      = errors.New("store: the default plan cannot be priced")
	ErrPlanInUse          = errors.New("store: the plan is referenced by billing rows")
)

// One row per account; no row means never trialed and never subscribed.
type BillingRow struct {
	ID                    string     `db:"id" json:"id"`
	AccountID             string     `db:"account_id" json:"account_id"`
	PlanID                string     `db:"plan_id" json:"plan_id"`
	FallbackPlanID        *string    `db:"fallback_plan_id" json:"fallback_plan_id"`
	SubscriptionID        *string    `db:"subscription_id" json:"subscription_id"`
	PendingSubscriptionID *string    `db:"pending_subscription_id" json:"pending_subscription_id"`
	PendingStartedAt      *time.Time `db:"pending_started_at" json:"pending_started_at"`
	PendingPlanID         *string    `db:"pending_plan_id" json:"pending_plan_id"`
	PendingPriceCents     *int       `db:"pending_price_cents" json:"pending_price_cents"`
	PendingPhone          *string    `db:"pending_phone" json:"pending_phone"`
	PendingFCD            *time.Time `db:"pending_fcd" json:"pending_fcd"`
	CancelRetryIDs        []string   `db:"cancel_retry_ids" json:"cancel_retry_ids"`
	CFSubscriptionID      *string    `db:"cf_subscription_id" json:"cf_subscription_id"`
	PriceCents            *int       `db:"price_cents" json:"price_cents"`
	Phone                 *string    `db:"phone" json:"phone"`
	Status                string     `db:"status" json:"status"`
	TrialEndsAt           *time.Time `db:"trial_ends_at" json:"trial_ends_at"`
	CurrentPeriodEnd      *time.Time `db:"current_period_end" json:"current_period_end"`
	ProvisionalUntil      *time.Time `db:"provisional_until" json:"provisional_until"`
	MandateChargedAt      *time.Time `db:"mandate_charged_at" json:"mandate_charged_at"`
	LiveEventAt           *time.Time `db:"live_event_at" json:"live_event_at"`
	PendingEventAt        *time.Time `db:"pending_event_at" json:"pending_event_at"`
	ReconciledAt          *time.Time `db:"reconciled_at" json:"reconciled_at"`
	CanceledAt            *time.Time `db:"canceled_at" json:"canceled_at"`
	CreatedAt             time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt             time.Time  `db:"updated_at" json:"updated_at"`
}

// An abandoned checkout: a subscribe that never reached a mandate.
// Such a row converts to a trial; the §5 matrix rejects everything else.
func (r BillingRow) Fresh() bool {
	return r.Status == BillingPending && r.SubscriptionID == nil &&
		r.MandateChargedAt == nil && r.CurrentPeriodEnd == nil && r.TrialEndsAt == nil
}

func (p Plan) Synced() bool { return p.CashfreePlanID != nil && p.CashfreePlanPriceCents != nil }

func (db *DB) BillingRowByAccount(ctx context.Context, accountID string) (BillingRow, error) {
	return one[BillingRow](ctx, db, `SELECT * FROM billing_subscriptions WHERE account_id = $1`, accountID)
}

// Starts the trial on a missing row or converts an abandoned checkout and
// moves the account onto the paid plan, in one transaction. retryPending is
// the abandoned checkout's mandate whose Cashfree cancellation failed; it
// joins the retry list for the sweeper.
func (db *DB) BeginBillingTrial(ctx context.Context, accountID, planID, fallbackPlanID string, trialEnds time.Time, retryPending string) (BillingRow, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return BillingRow{}, err
	}
	defer tx.Rollback(ctx)
	rows, _ := tx.Query(ctx, `SELECT * FROM billing_subscriptions WHERE account_id = $1 FOR UPDATE`, accountID)
	row, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[BillingRow])
	var convert bool
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		convert = false
	case err != nil:
		return BillingRow{}, err
	default:
		if !row.Fresh() {
			return BillingRow{}, ErrBillingNotEligible
		}
		convert = true
	}
	retryIDs := row.CancelRetryIDs
	if retryPending != "" && !slices.Contains(retryIDs, retryPending) {
		retryIDs = append(retryIDs, retryPending)
	}
	var saved BillingRow
	if convert {
		rows, _ = tx.Query(ctx, `
			UPDATE billing_subscriptions SET plan_id = $2, fallback_plan_id = NULLIF($3, '')::uuid,
				status = 'trial', trial_ends_at = $4, cancel_retry_ids = $5, updated_at = now(),
				pending_subscription_id = NULL, pending_started_at = NULL, pending_plan_id = NULL,
				pending_price_cents = NULL, pending_phone = NULL, pending_fcd = NULL, pending_event_at = NULL
			WHERE id = $1 RETURNING *`, row.ID, planID, fallbackPlanID, trialEnds, orEmpty(retryIDs))
	} else {
		rows, _ = tx.Query(ctx, `
			INSERT INTO billing_subscriptions (account_id, plan_id, fallback_plan_id, status, trial_ends_at)
			VALUES ($1, $2, NULLIF($3, '')::uuid, 'trial', $4)
			ON CONFLICT (account_id) DO NOTHING RETURNING *`, accountID, planID, fallbackPlanID, trialEnds)
	}
	if saved, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[BillingRow]); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BillingRow{}, ErrBillingNotEligible // a racing request started the trial first
		}
		return BillingRow{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE accounts SET plan_id = $2 WHERE id = $1`, accountID, planID)
	if err != nil || tag.RowsAffected() != 1 {
		return BillingRow{}, err
	}
	return saved, tx.Commit(ctx)
}

// Operator to-dos. The account id has no FK on purpose: the alert outlives
// the deleted account row.
type BillingAlert struct {
	ID             int64      `db:"id" json:"id"`
	Kind           string     `db:"kind" json:"kind"`
	AccountID      *string    `db:"account_id" json:"account_id"`
	SubscriptionID *string    `db:"subscription_id" json:"subscription_id"`
	PaymentID      *string    `db:"payment_id" json:"payment_id"`
	AmountCents    *int       `db:"amount_cents" json:"amount_cents"`
	Detail         []byte     `db:"detail" json:"detail"`
	CreatedAt      time.Time  `db:"created_at" json:"created_at"`
	ResolvedAt     *time.Time `db:"resolved_at" json:"resolved_at"`
}

func (db *DB) InsertBillingAlert(ctx context.Context, a BillingAlert) (BillingAlert, error) {
	rows, _ := db.Pool.Query(ctx, `
		INSERT INTO billing_alerts (kind, account_id, subscription_id, payment_id, amount_cents, detail)
		VALUES ($1, $2, $3, $4, $5, COALESCE($6, '{}'::jsonb)) RETURNING *`,
		a.Kind, a.AccountID, a.SubscriptionID, a.PaymentID, a.AmountCents, a.Detail)
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[BillingAlert])
}

func (db *DB) OpenBillingAlerts(ctx context.Context) ([]BillingAlert, error) {
	return many[BillingAlert](ctx, db, `SELECT * FROM billing_alerts WHERE resolved_at IS NULL ORDER BY id`)
}

func (db *DB) ResolveBillingAlert(ctx context.Context, id int64) error {
	return db.exec(ctx, `UPDATE billing_alerts SET resolved_at = now() WHERE id = $1 AND resolved_at IS NULL`, id)
}
