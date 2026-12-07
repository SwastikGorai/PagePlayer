package service

import (
	"context"
	"errors"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/store"
)

const billingFCDMinLead = 48 * time.Hour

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
	return false // the Cashfree client arrives with subscribe
}
