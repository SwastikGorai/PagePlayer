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

// The fresh-pending window: a double-click guard, nothing more.
const BillingPendingSupersede = time.Minute

var ErrPlanUnsynced = errors.New("store: the plan is not synced to cashfree")

// subscribeEligible is the row-state gate for a new checkout: an active row
// only ever takes a replacement, a pending checkout must be stale enough to
// supersede, and operator states never take one.
func subscribeEligible(row BillingRow, replace bool) bool {
	switch row.Status {
	case BillingTrial, BillingEnded, BillingCanceled, BillingExpired, BillingPastDue:
		return true
	case BillingPending:
		return row.PendingSubscriptionID == nil ||
			row.PendingStartedAt == nil || row.PendingStartedAt.Before(time.Now().Add(-BillingPendingSupersede))
	case BillingActive:
		return replace
	}
	return false
}

// The subscribe write: pending columns only — status, the live mandate and
// every user-facing date are untouched until Cashfree confirms. The synced
// plan and its price are read in the same transaction, so a concurrent
// re-sync cannot split what Cashfree bills from what the row snapshots.
// Returns the saved row, the Cashfree plan id and the price it bills.
func (db *DB) BeginBillingSubscribe(ctx context.Context, accountID, planID, subscriptionID, phone string,
	firstCharge *time.Time, replace bool, retryPending string) (BillingRow, string, int, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return BillingRow{}, "", 0, err
	}
	defer tx.Rollback(ctx)
	var cfPlanID string
	var cfPrice int
	if err := tx.QueryRow(ctx, `
		SELECT cashfree_plan_id, cashfree_plan_price_cents FROM plans
		WHERE id = $1 AND is_public AND price_cents IS NOT NULL
			AND cashfree_plan_id IS NOT NULL AND cashfree_plan_price_cents IS NOT NULL`,
		planID).Scan(&cfPlanID, &cfPrice); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BillingRow{}, "", 0, ErrPlanUnsynced
		}
		return BillingRow{}, "", 0, err
	}
	rows, _ := tx.Query(ctx, `SELECT * FROM billing_subscriptions WHERE account_id = $1 FOR UPDATE`, accountID)
	row, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[BillingRow])
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		row = BillingRow{}
	case err != nil:
		return BillingRow{}, "", 0, err
	case !subscribeEligible(row, replace):
		return BillingRow{}, "", 0, ErrBillingNotEligible
	}
	retryIDs := row.CancelRetryIDs
	if retryPending != "" && !slices.Contains(retryIDs, retryPending) {
		retryIDs = append(retryIDs, retryPending)
	}
	if row.ID == "" {
		rows, _ = tx.Query(ctx, `
			INSERT INTO billing_subscriptions (account_id, plan_id, status,
				pending_subscription_id, pending_started_at, pending_plan_id, pending_price_cents,
				pending_phone, pending_fcd, cancel_retry_ids)
			VALUES ($1, $2, 'pending_auth', $3, now(), $2, $4, $5, $6, COALESCE($7, '{}'::text[]))
			RETURNING *`, accountID, planID, subscriptionID, cfPrice, phone, firstCharge, orEmpty(retryIDs))
	} else {
		rows, _ = tx.Query(ctx, `
			UPDATE billing_subscriptions SET pending_subscription_id = $3, pending_started_at = now(),
				pending_plan_id = $2, pending_price_cents = $4, pending_phone = $5, pending_fcd = $6,
				cancel_retry_ids = $7, updated_at = now()
			WHERE id = $1 RETURNING *`, row.ID, planID, subscriptionID, cfPrice, phone, firstCharge, orEmpty(retryIDs))
	}
	var saved BillingRow
	if saved, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[BillingRow]); err != nil {
		return BillingRow{}, "", 0, err
	}
	return saved, cfPlanID, cfPrice, tx.Commit(ctx)
}

// Clears an in-flight checkout — only when the pending id still matches, so a
// newer checkout survives — and deletes a fresh row that never got further.
// Idempotent: nothing pending is not an error.
func (db *DB) ClearBillingPending(ctx context.Context, accountID, subscriptionID string) error {
	tag, err := db.Pool.Exec(ctx, `
		DELETE FROM billing_subscriptions WHERE account_id = $1 AND pending_subscription_id = $2
			AND status = 'pending_auth' AND subscription_id IS NULL AND mandate_charged_at IS NULL
			AND current_period_end IS NULL AND trial_ends_at IS NULL`, accountID, subscriptionID)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	_, err = db.Pool.Exec(ctx, `
		UPDATE billing_subscriptions SET pending_subscription_id = NULL, pending_started_at = NULL,
			pending_plan_id = NULL, pending_price_cents = NULL, pending_phone = NULL, pending_fcd = NULL,
			pending_event_at = NULL, updated_at = now()
		WHERE account_id = $1 AND pending_subscription_id = $2`, accountID, subscriptionID)
	return err
}

// A cancellation Cashfree refused: the mandate stays listed until the
// sweeper or a webhook confirms it dead. An id already listed is a no-op.
func (db *DB) AppendBillingCancelRetry(ctx context.Context, accountID, subscriptionID string) error {
	_, err := db.Pool.Exec(ctx, `
		UPDATE billing_subscriptions SET cancel_retry_ids = array_append(cancel_retry_ids, $2), updated_at = now()
		WHERE account_id = $1 AND NOT $2 = ANY(cancel_retry_ids)`, accountID, subscriptionID)
	return err
}

// Records which Cashfree plan the billing amount follows. The write only
// lands while the local price still matches the one that was published, so a
// re-sync can never point the row at an amount the plan no longer has.
func (db *DB) SavePlanSync(ctx context.Context, planID, cashfreePlanID string, priceCents int) (Plan, error) {
	return one[Plan](ctx, db, `
		UPDATE plans SET cashfree_plan_id = $2, cashfree_plan_price_cents = $3
		WHERE id = $1 AND price_cents = $3 RETURNING *`, planID, cashfreePlanID, priceCents)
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
