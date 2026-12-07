package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/cashfree"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

const (
	billingFCDMinLead = 48 * time.Hour
	billingCurrency  = "USD"
)

// Cashfree requires a phone for every subscription mandate.
var phonePattern = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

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

type SubscribeInput struct {
	PlanID string `json:"plan_id"`
	Name   string `json:"name"`
	Phone  string `json:"phone"`
	Intent string `json:"intent"` // "replace": a new card for a live subscription
}

type SubscribeView struct {
	SessionID        string     `json:"subscription_session_id"`
	CFEnv            string     `json:"cf_env"`
	NextChargeIso    *time.Time `json:"next_charge_iso"`
	NextChargeApprox bool       `json:"next_charge_approx"`
}

// Subscribe opens a hosted checkout: pending columns only — status, the live
// mandate and every user-facing date stay untouched until Cashfree confirms.
// The write happens before the Cashfree call, so no event can arrive for a
// subscription that does not exist; a failed call cleans up after itself.
func (s *Service) Subscribe(ctx context.Context, account store.Account, in SubscribeInput) (SubscribeView, error) {
	var out SubscribeView
	if err := checkID(in.PlanID); err != nil {
		return out, err
	}
	if !s.Cfg.BillingOn || s.Cashfree == nil {
		return out, errNotFound
	}
	phone := strings.TrimSpace(in.Phone)
	if !phonePattern.MatchString(phone) {
		return out, fail(Invalid, "phone must be 7 to 15 digits, optionally starting with +")
	}
	plan, err := s.DB.PlanByID(ctx, in.PlanID)
	if err != nil {
		return out, lookup(err)
	}
	if !plan.IsPublic || plan.PriceCents == nil || !plan.Synced() {
		return out, fail(Invalid, "this plan is not purchasable")
	}
	row, err := s.DB.BillingRowByAccount(ctx, account.ID)
	if err != nil && !errors.Is(err, store.ErrNoRow) {
		return out, err
	}
	if err == nil && !subscribeAllowed(row, in.Intent == "replace") {
		return out, subscribeRefusal(row)
	}
	// A stale checkout is superseded: cancel it best-effort first, a failure
	// joins the retry list inside the write.
	var retryPending string
	if err == nil && row.PendingSubscriptionID != nil && stalePending(row) {
		if !s.cancelMandate(ctx, *row.PendingSubscriptionID) {
			retryPending = *row.PendingSubscriptionID
		}
	}
	fcd := firstChargeBase(row, time.Now())
	if fcd != nil {
		fcd, _ = nextCharge(fcd, time.Now())
	}
	subID := fmt.Sprintf("pp-%s-%d", account.ID, time.Now().UnixNano())
	_, cfPlanID, cfPrice, err := s.DB.BeginBillingSubscribe(ctx, account.ID, plan.ID, subID, phone, fcd, in.Intent == "replace", retryPending)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrBillingNotEligible):
			return out, fail(Conflict, "a billing change raced this request — try again")
		case errors.Is(err, store.ErrPlanUnsynced):
			return out, fail(Invalid, "this plan is not purchasable anymore")
		}
		return out, err
	}
	session, err := s.Cashfree.CreateSubscription(ctx, cashfree.SubscriptionInput{
		SubscriptionID: subID, PlanID: cfPlanID, PlanName: plan.Name, Currency: billingCurrency,
		AmountCents: cfPrice, CustomerEmail: account.Email, CustomerName: strings.TrimSpace(in.Name),
		CustomerPhone: phone, FirstChargeTime: fcd, ReturnURL: s.billingReturnURL(),
	})
	if err != nil {
		s.DB.ClearBillingPending(ctx, account.ID, subID) // best-effort: the user may retry at once
		return out, err
	}
	out.SessionID, out.CFEnv = session.SessionID, s.Cfg.CashfreeEnv
	out.NextChargeIso, out.NextChargeApprox = nextCharge(fcd, time.Now())
	return out, nil
}

func stalePending(row store.BillingRow) bool {
	return row.PendingStartedAt == nil || row.PendingStartedAt.Before(time.Now().Add(-store.BillingPendingSupersede))
}

func subscribeAllowed(row store.BillingRow, replace bool) bool {
	switch row.Status {
	case store.BillingTrial, store.BillingEnded, store.BillingCanceled, store.BillingExpired, store.BillingPastDue:
		return true
	case store.BillingPending:
		return row.PendingSubscriptionID == nil || stalePending(row)
	case store.BillingActive:
		return replace
	}
	return false
}

func subscribeRefusal(row store.BillingRow) error {
	switch row.Status {
	case store.BillingRevoked:
		return fail(Conflict, "billing for this account was ended by the operator")
	case store.BillingGranted:
		return fail(Conflict, "this account's plan is operator-provided")
	case store.BillingPaused:
		return fail(Conflict, "this subscription is paused")
	case store.BillingActive:
		return fail(Conflict, "already subscribed — replace the card instead")
	case store.BillingPending:
		return fail(Conflict, "a checkout is already in progress — cancel it or wait a minute")
	}
	return fail(Conflict, "this billing state cannot subscribe")
}

func (s *Service) billingReturnURL() string {
	return strings.TrimRight(s.Cfg.PublicBaseURL, "/") + "/app/?billing=return"
}

// SyncPlan publishes the plan's price at Cashfree. Plan ids are versioned and
// never reused: every sync mints pp-plan-<slug>-<price>-<n> with a monotonic
// n, so re-syncing after any edit is always safe. The write only lands while
// the local price still matches what was published.
func (s *Service) SyncPlan(ctx context.Context, id string) (store.Plan, error) {
	if err := checkID(id); err != nil {
		return store.Plan{}, err
	}
	if !s.Cfg.BillingOn || s.Cashfree == nil {
		return store.Plan{}, errNotFound
	}
	plan, err := s.DB.PlanByID(ctx, id)
	if err != nil {
		return store.Plan{}, lookup(err)
	}
	if plan.PriceCents == nil {
		return store.Plan{}, fail(Invalid, "set a price before creating the plan in cashfree")
	}
	cfID := fmt.Sprintf("pp-plan-%s-%d-%d", plan.Slug, *plan.PriceCents, planVersion(plan.CashfreePlanID, plan.Slug)+1)
	if err := s.Cashfree.CreatePlan(ctx, cfID, plan.Name, *plan.PriceCents, billingCurrency); err != nil {
		return store.Plan{}, err
	}
	// A failed write below leaves an unreferenced Cashfree plan behind: ids
	// are never reused, so the next sync simply mints a higher one.
	saved, err := s.DB.SavePlanSync(ctx, plan.ID, cfID, *plan.PriceCents)
	if err != nil {
		if errors.Is(err, store.ErrNoRow) {
			return store.Plan{}, fail(Conflict, "the price changed while syncing — sync again")
		}
		return store.Plan{}, err
	}
	return saved, nil
}

// planVersion reads the monotonic counter off the current id, when it carries
// one: pp-plan-<slug>-<price>-<n>.
func planVersion(cfID *string, slug string) int {
	if cfID == nil {
		return 0
	}
	m := regexp.MustCompile(`^pp-plan-` + regexp.QuoteMeta(slug) + `-[0-9]+-([0-9]+)$`).FindStringSubmatch(*cfID)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// CancelCheckout is the user's back-out button: it drops only the pending
// checkout, never the live subscription. A cancel Cashfree refuses keeps the
// checkout pending and listed for retry, and fails so the interface can say
// so; nothing pending is an idempotent no-op.
func (s *Service) CancelCheckout(ctx context.Context, account store.Account) error {
	if !s.Cfg.BillingOn {
		return errNotFound
	}
	row, err := s.DB.BillingRowByAccount(ctx, account.ID)
	if err != nil && !errors.Is(err, store.ErrNoRow) {
		return err
	}
	if err == nil && row.PendingSubscriptionID != nil {
		id := *row.PendingSubscriptionID
		if !s.cancelMandate(ctx, id) {
			if err := s.DB.AppendBillingCancelRetry(ctx, account.ID, id); err != nil {
				return err
			}
			return fail(Conflict, "the cancellation could not reach cashfree — it will be retried")
		}
		return s.DB.ClearBillingPending(ctx, account.ID, id)
	}
	return nil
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
	view.Status = billingDisplayStatus(row, time.Now(), store.BillingPeriodBuffer, s.billingGrace())
	view.TrialEndsAt, view.CurrentPeriodEnd = row.TrialEndsAt, row.CurrentPeriodEnd
	view.PendingCheckout = row.PendingSubscriptionID != nil
	if row.PendingStartedAt != nil && view.PendingCheckout && row.PendingStartedAt.Before(time.Now().Add(-store.BillingPendingSupersede)) {
		view.StaleAuth = true
	}
	if view.Status == "active" && row.CurrentPeriodEnd != nil && row.CurrentPeriodEnd.After(time.Now()) {
		view.NextCharge = &NextCharge{Cents: row.PriceCents, Iso: row.CurrentPeriodEnd}
	}
	return view, nil
}

func (s *Service) billingGrace() time.Duration {
	if s.Cfg.BillingGrace <= 0 {
		return store.DefaultBillingGrace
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
