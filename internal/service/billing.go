package service

import (
	"context"
	"errors"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/store"
)

const (
	billingFCDMinLead       = 48 * time.Hour
	billingPeriodBuffer     = 48 * time.Hour
	billingPendingSupersede = time.Minute
)

var errTrialUsed = fail(Conflict, "this account already used its trial or has a subscription")

// Starts the 7-day trial: the row and accounts.plan_id only; no Cashfree call.
// Eligibility per the §5 matrix — no row, or a fresh abandoned checkout that
// converts; everything else refuses.
func (s *Service) StartTrial(ctx context.Context, account store.Account, planID string) error {
	if err := checkID(planID); err != nil {
		return err
	}
	if !s.Cfg.BillingOn {
		return errNotFound
	}
	plan, err := s.DB.PlanByID(ctx, planID)
	if err != nil {
		return lookup(err)
	}
	switch {
	case !plan.IsPublic || plan.PriceCents == nil:
		return fail(Invalid, "this plan is not for sale")
	case !plan.Synced():
		return fail(Invalid, "this plan is not purchasable yet")
	case s.unverified(account):
		return fail(Forbidden, "confirm your email address before starting a trial")
	}
	row, err := s.DB.BillingRowByAccount(ctx, account.ID)
	if err != nil && !errors.Is(err, store.ErrNoRow) {
		return err
	}
	var retryPending string
	if err == nil {
		if !row.Fresh() {
			return errTrialUsed
		}
		if id := row.PendingSubscriptionID; id != nil && !s.cancelMandate(ctx, *id) {
			retryPending = *id
		}
	}
	trial := s.Cfg.BillingTrial
	if trial <= 0 {
		trial = 7 * 24 * time.Hour
	}
	if _, err := s.DB.BeginBillingTrial(ctx, account.ID, plan.ID, s.trialFallback(ctx, account), time.Now().Add(trial), retryPending); err != nil {
		if errors.Is(err, store.ErrBillingNotEligible) {
			return errTrialUsed
		}
		return err
	}
	return nil
}

// The plan the guard falls back to when the trial lapses: the plan the account
// is on now, when that one is unpriced; the default plan otherwise.
func (s *Service) trialFallback(ctx context.Context, account store.Account) string {
	if plan, err := s.DB.PlanByID(ctx, account.PlanID); err == nil && plan.PriceCents == nil {
		return plan.ID
	}
	if plan, err := s.DB.DefaultPlan(ctx); err == nil {
		return plan.ID
	}
	return ""
}

// Best-effort mandate cancellation; false means the id joins the retry list.
func (s *Service) cancelMandate(ctx context.Context, subscriptionID string) bool {
	return s.Cashfree != nil && s.Cashfree.CancelSubscription(ctx, subscriptionID) == nil
}

func (s *Service) VerifyWebhook(timestamp, body, signature string) error {
	if s.Cashfree == nil {
		return errors.New("billing is off")
	}
	return s.Cashfree.VerifyWebhook(timestamp, body, signature)
}

type NextCharge struct {
	Cents  *int       `json:"cents"`
	Iso    *time.Time `json:"iso"`
	Approx bool       `json:"approx"`
}

type BillingPayment struct {
	Cents       int       `json:"cents"`
	Iso         time.Time `json:"iso"`
	Status      string    `json:"status"`
	CFPaymentID string    `json:"cf_payment_id"`
}

type BillingView struct {
	Plan             store.Plan       `json:"plan"`
	PriceCents       *int             `json:"price_cents"`
	Status           string           `json:"status"`
	PendingCheckout  bool             `json:"pending_checkout"`
	TrialEndsAt      *time.Time       `json:"trial_ends_at,omitempty"`
	CurrentPeriodEnd *time.Time       `json:"current_period_end,omitempty"`
	NextCharge       *NextCharge      `json:"next_charge,omitempty"`
	ReplaceConflict  bool             `json:"replace_conflict"`
	StaleAuth        bool             `json:"stale_auth"`
	Payments         []BillingPayment `json:"payments"`
}

type MeBilling struct {
	On               bool       `json:"on"`
	Status           string     `json:"status"`
	TrialEndsAt      *time.Time `json:"trial_ends_at,omitempty"`
	CurrentPeriodEnd *time.Time `json:"current_period_end,omitempty"`
}

func (s *Service) BillingFor(ctx context.Context, account store.Account) (BillingView, error) {
	view := BillingView{Status: "none", Payments: []BillingPayment{}}
	plan, err := s.DB.EffectivePlan(ctx, account.ID, s.Cfg.BillingGrace)
	if err != nil {
		return view, err
	}
	view.Plan = plan
	row, err := s.DB.BillingRowByAccount(ctx, account.ID)
	if errors.Is(err, store.ErrNoRow) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	if plan, err = s.DB.PlanByID(ctx, row.PlanID); err == nil {
		view.Plan = plan
	} else if !errors.Is(err, store.ErrNoRow) {
		return view, err
	}
	view.PriceCents = row.PriceCents
	view.Status = billingDisplayStatus(row, time.Now(), billingPeriodBuffer, s.billingGrace())
	view.TrialEndsAt, view.CurrentPeriodEnd = row.TrialEndsAt, row.CurrentPeriodEnd
	view.PendingCheckout = row.PendingSubscriptionID != nil
	if row.PendingStartedAt != nil && view.PendingCheckout && row.PendingStartedAt.Before(time.Now().Add(-billingPendingSupersede)) {
		view.StaleAuth = true
	}
	if view.Status == "active" && row.CurrentPeriodEnd != nil && row.CurrentPeriodEnd.After(time.Now()) {
		view.NextCharge = &NextCharge{Cents: row.PriceCents, Iso: row.CurrentPeriodEnd}
	}
	return view, nil
}

func (s *Service) billingGrace() time.Duration {
	if s.Cfg.BillingGrace <= 0 {
		return 72 * time.Hour
	}
	return s.Cfg.BillingGrace
}

// The display derivation: every lapsed window renders ended; granted and
// revoked always render as themselves.
func billingDisplayStatus(row store.BillingRow, now time.Time, buffer, grace time.Duration) string {
	until := func(t *time.Time, extra time.Duration) bool { return t != nil && !t.Add(extra).Before(now) }
	switch row.Status {
	case store.BillingGranted, store.BillingRevoked:
		return row.Status
	case store.BillingPending:
		if row.PendingSubscriptionID != nil {
			return store.BillingPending
		}
		return "none"
	case store.BillingTrial:
		if until(row.TrialEndsAt, 0) {
			return "trial"
		}
		return "trial_ended"
	case store.BillingActive:
		if until(maxTime(row.CurrentPeriodEnd, row.ProvisionalUntil), buffer) {
			return "active"
		}
		return "ended"
	case store.BillingPaused:
		if until(row.CurrentPeriodEnd, buffer) {
			return "paused"
		}
	case store.BillingCanceled:
		if until(row.CurrentPeriodEnd, buffer) {
			return "canceled"
		}
	case store.BillingExpired:
		if until(row.CurrentPeriodEnd, buffer) {
			return "card_expired"
		}
	case store.BillingPastDue:
		if until(row.CurrentPeriodEnd, grace) {
			return "past_due"
		}
	}
	return "ended"
}

func maxTime(a, b *time.Time) *time.Time {
	switch {
	case a == nil:
		return b
	case b == nil || a.After(*b):
		return a
	default:
		return b
	}
}

type BillingPreview struct {
	NextChargeIso    *time.Time `json:"next_charge_iso"`
	NextChargeApprox bool       `json:"next_charge_approx"`
	PriceCents       int        `json:"price_cents"`
}

func (s *Service) BillingPreview(ctx context.Context, account store.Account, planID string) (BillingPreview, error) {
	var out BillingPreview
	if err := checkID(planID); err != nil {
		return out, err
	}
	plan, err := s.DB.PlanByID(ctx, planID)
	if err != nil {
		return out, lookup(err)
	}
	if !plan.IsPublic || !plan.Synced() {
		return out, fail(Invalid, "this plan is not purchasable")
	}
	out.PriceCents = *plan.CashfreePlanPriceCents
	row, err := s.DB.BillingRowByAccount(ctx, account.ID)
	if err != nil && !errors.Is(err, store.ErrNoRow) {
		return out, err
	}
	out.NextChargeIso, out.NextChargeApprox = nextCharge(firstChargeBase(row, time.Now()), time.Now())
	return out, nil
}

// The end of the period already granted: the truthful period while it runs,
// or the trial end while the trial runs, whichever is later.
func firstChargeBase(row store.BillingRow, now time.Time) *time.Time {
	var base *time.Time
	if row.CurrentPeriodEnd != nil && row.CurrentPeriodEnd.After(now) {
		base = row.CurrentPeriodEnd
	}
	if row.Status == store.BillingTrial && row.TrialEndsAt != nil && row.TrialEndsAt.After(now) &&
		(base == nil || row.TrialEndsAt.After(*base)) {
		base = row.TrialEndsAt
	}
	return base
}

// The first charge never lands earlier than the granted period's end, and no
// earlier than the minimum lead Cashfree can schedule a debit for.
func nextCharge(base *time.Time, now time.Time) (*time.Time, bool) {
	if base == nil {
		return nil, true
	}
	lead := now.Add(billingFCDMinLead)
	if base.Before(lead) {
		return &lead, true
	}
	return base, false
}
