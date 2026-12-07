package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

// optional tells a JSON null apart from an absent field.
type optional[T any] struct {
	set   bool
	value *T
}

func (o *optional[T]) UnmarshalJSON(raw []byte) error {
	o.set = true
	if string(raw) == "null" {
		return nil
	}
	o.value = new(T)
	return json.Unmarshal(raw, o.value)
}

func (o optional[T]) applied(dst **T) {
	if o.set {
		*dst = o.value
	}
}

type PlanInput struct {
	Slug              *string       `json:"slug"`
	Name              *string       `json:"name"`
	Description       *string       `json:"description"`
	PriceLabel        *string       `json:"price_label"`
	PriceCents        optional[int] `json:"price_cents"`
	MaxSites          *int          `json:"max_sites"`
	CharsPerMonth     *int64        `json:"chars_per_month"`
	MaxNewPostsPerDay *int          `json:"max_new_posts_per_day"`
	Engines           *[]string     `json:"engines"`
	IsDefault         *bool         `json:"is_default"`
	IsPublic          *bool         `json:"is_public"`
	Sort              *int          `json:"sort"`
}

type AccountInput struct {
	PlanID *string `json:"plan_id"`
	Status *string `json:"status"`
}

type PublicBilling struct {
	On        bool `json:"on"`
	TrialDays int  `json:"trial_days"`
}

type PublicPlan struct {
	store.Plan
	Purchasable bool `json:"purchasable"`
}

type PublicPlans struct {
	SignupMode config.SignupMode `json:"signup_mode"`
	Billing    PublicBilling     `json:"billing"`
	Plans      []PublicPlan      `json:"plans"`
	Mail       bool              `json:"mail"`
	Providers  []string          `json:"providers"`
	TermsURL   string            `json:"terms_url,omitempty"`
	PrivacyURL string            `json:"privacy_url,omitempty"`
}

type PlanSave struct {
	store.Plan
	Grandfathered int `json:"grandfathered,omitempty"`
}

type AccountView struct {
	store.AccountRow
	Plan                   store.Plan `json:"plan"`
	Billing                MeBilling  `json:"billing"`
	NeedsEmailVerification bool       `json:"needs_email_verification"`
	HasPassword            bool       `json:"has_password"`
}

type EngineView struct {
	Engine string   `json:"engine"`
	Ready  bool     `json:"ready"`
	Voices []string `json:"voices"`
}

func (s *Service) savePlan(ctx context.Context, plan store.Plan, in PlanInput) (PlanSave, error) {
	wasDefault := plan.IsDefault
	set(&plan.Name, in.Name)
	set(&plan.Description, in.Description)
	set(&plan.PriceLabel, in.PriceLabel)
	in.PriceCents.applied(&plan.PriceCents)
	set(&plan.MaxSites, in.MaxSites)
	set(&plan.CharsPerMonth, in.CharsPerMonth)
	set(&plan.MaxNewPostsPerDay, in.MaxNewPostsPerDay)
	set(&plan.Engines, in.Engines)
	set(&plan.IsDefault, in.IsDefault)
	set(&plan.IsPublic, in.IsPublic)
	set(&plan.Sort, in.Sort)
	switch {
	case !slugPattern.MatchString(plan.Slug):
		return PlanSave{}, fail(Invalid, "slug must be lowercase letters, digits and dashes")
	case strings.TrimSpace(plan.Name) == "":
		return PlanSave{}, fail(Invalid, "name is required")
	case plan.MaxSites < 0 || plan.CharsPerMonth < 0 || plan.MaxNewPostsPerDay < 0:
		return PlanSave{}, fail(Invalid, "max_sites, chars_per_month and max_new_posts_per_day cannot be negative")
	case plan.PriceCents != nil && *plan.PriceCents < 10:
		return PlanSave{}, fail(Invalid, "price_cents is an amount in US cents and cannot be under $0.10")
	case wasDefault && !plan.IsDefault:
		return PlanSave{}, fail(Invalid, "there must be a default plan: make another plan the default instead")
	}
	for _, engine := range plan.Engines {
		if strings.TrimSpace(engine) == "" {
			return PlanSave{}, fail(Invalid, "engines cannot contain an empty name")
		}
	}
	saved, grandfathered, err := s.DB.SavePlan(ctx, plan)
	switch {
	case errors.Is(err, store.ErrDefaultPriced):
		return PlanSave{}, fail(Invalid, "the default plan cannot be priced; price another plan")
	case errors.Is(err, store.ErrPlanInUse):
		return PlanSave{}, fail(Invalid, "this plan has billing rows and cannot lose its price")
	}
	return PlanSave{saved, grandfathered}, err
}

func (s *Service) CreatePlan(ctx context.Context, in PlanInput) (PlanSave, error) {
	plan := store.Plan{IsPublic: true}
	set(&plan.Slug, in.Slug)
	if _, err := s.DB.PlanBySlug(ctx, plan.Slug); err == nil {
		return PlanSave{}, fail(Conflict, "a plan with this slug exists")
	}
	return s.savePlan(ctx, plan, in)
}

func (s *Service) UpdatePlan(ctx context.Context, id string, in PlanInput) (PlanSave, error) {
	if err := checkID(id); err != nil {
		return PlanSave{}, err
	}
	plan, err := s.DB.PlanByID(ctx, id)
	if err != nil {
		return PlanSave{}, lookup(err)
	}
	if in.Slug != nil && *in.Slug != plan.Slug {
		return PlanSave{}, fail(Invalid, "slug cannot change")
	}
	return s.savePlan(ctx, plan, in)
}

func (s *Service) Plans(ctx context.Context) ([]store.Plan, error) {
	return s.DB.ListPlans(ctx, false)
}

func (s *Service) PublicPlans(ctx context.Context) (PublicPlans, error) {
	list, err := s.DB.ListPlans(ctx, true)
	mode := s.Cfg.SignupMode
	if mode == "" {
		mode = config.SignupClosed
	}
	plans := make([]PublicPlan, len(list))
	for i, p := range list {
		plans[i] = PublicPlan{p, p.Synced()}
	}
	trialDays := 0
	if s.Cfg.BillingOn {
		trialDays = int(math.Ceil(s.Cfg.BillingTrial.Hours() / 24)) // 36h is a 2-day trial, not 1
		if s.Cfg.BillingTrial <= 0 {
			trialDays = 7
		}
	}
	return PublicPlans{mode, PublicBilling{s.Cfg.BillingOn, trialDays}, plans,
		s.Mail != nil, s.LoginProviders(), s.Cfg.TermsURL, s.Cfg.PrivacyURL}, err
}

func (s *Service) Accounts(ctx context.Context, status, email string) ([]store.AccountRow, error) {
	return s.DB.ListAccounts(ctx, status, email, listLimit)
}

type Overview struct {
	store.Overview
	SignupMode config.SignupMode `json:"signup_mode"`
}

func (s *Service) Overview(ctx context.Context) (Overview, error) {
	o, err := s.DB.Overview(ctx)
	mode := s.Cfg.SignupMode
	if mode == "" {
		mode = config.SignupClosed
	}
	return Overview{o, mode}, err
}

func (s *Service) AccountView(ctx context.Context, id string) (AccountView, error) {
	if err := checkID(id); err != nil {
		return AccountView{}, err
	}
	row, err := s.DB.AccountRowByID(ctx, id)
	if err != nil {
		return AccountView{}, lookup(err)
	}
	plan, err := s.DB.EffectivePlan(ctx, row.ID, s.Cfg.BillingGrace)
	if err != nil {
		return AccountView{}, err
	}
	billing, err := s.meBilling(ctx, id)
	return AccountView{row, plan, billing, s.unverified(row.Account), row.PasswordHash != ""}, err
}

func (s *Service) meBilling(ctx context.Context, accountID string) (MeBilling, error) {
	billing := MeBilling{On: s.Cfg.BillingOn, Status: "none"}
	if !s.Cfg.BillingOn {
		return billing, nil
	}
	row, err := s.DB.BillingRowByAccount(ctx, accountID)
	if errors.Is(err, store.ErrNoRow) {
		return billing, nil
	}
	if err != nil {
		return billing, err
	}
	billing.Status = billingDisplayStatus(row, time.Now(), store.BillingPeriodBuffer, s.billingGrace())
	billing.TrialEndsAt, billing.CurrentPeriodEnd = row.TrialEndsAt, row.CurrentPeriodEnd
	return billing, nil
}

func (s *Service) UpdateAccount(ctx context.Context, id string, in AccountInput) (AccountView, error) {
	view, err := s.AccountView(ctx, id)
	if err != nil {
		return view, err
	}
	planID, status := view.PlanID, view.Status
	set(&planID, in.PlanID)
	set(&status, in.Status)
	if status != store.AccountPending && status != store.AccountActive && status != store.AccountSuspended {
		return view, fail(Invalid, "status must be pending, active or suspended")
	}
	if checkID(planID) != nil {
		return view, fail(Invalid, "plan_id is not a plan")
	}
	plan, err := s.DB.PlanByID(ctx, planID)
	if err != nil {
		return view, fail(Invalid, "plan_id is not a plan")
	}
	// Priced plans enter through a subscription or a grant; a bare plan_id
	// write would fall back in the guard the moment it landed.
	if plan.PriceCents != nil && planID != view.PlanID {
		return view, fail(Invalid, "priced plans are assigned by the billing grant flow")
	}
	if err := s.DB.UpdateAccount(ctx, id, planID, status); err != nil {
		return view, lookup(err)
	}
	return s.AccountView(ctx, id)
}

func (s *Service) Engines(ctx context.Context, account store.Account) ([]EngineView, error) {
	plan, err := s.DB.EffectivePlan(ctx, account.ID, s.Cfg.BillingGrace)
	if err != nil {
		return nil, err
	}
	return s.engines(plan.Engines), nil
}

func (s *Service) AllEngines() []EngineView {
	return s.engines(nil)
}

func (s *Service) engines(names []string) []EngineView {
	if len(names) == 0 && s.Pool != nil {
		names = s.Pool.Engines()
	}
	out := make([]EngineView, 0, len(names))
	for _, name := range names {
		view := EngineView{Engine: name, Voices: []string{}}
		if s.Pool != nil {
			if _, voices, err := s.Pool.Describe(name); err == nil {
				view.Ready = true
				for _, v := range voices {
					view.Voices = append(view.Voices, v.Name)
				}
			}
		}
		out = append(out, view)
	}
	return out
}

func planEngineError(plan store.Plan, engine string) error {
	return fail(Invalid, fmt.Sprintf("the %s engine is not in your plan (allowed: %s)", engine, strings.Join(plan.Engines, ", ")))
}
