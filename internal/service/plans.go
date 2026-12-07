package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

type PlanInput struct {
	Slug              *string   `json:"slug"`
	Name              *string   `json:"name"`
	Description       *string   `json:"description"`
	PriceLabel        *string   `json:"price_label"`
	MaxSites          *int      `json:"max_sites"`
	CharsPerMonth     *int64    `json:"chars_per_month"`
	MaxNewPostsPerDay *int      `json:"max_new_posts_per_day"`
	Engines           *[]string `json:"engines"`
	IsDefault         *bool     `json:"is_default"`
	IsPublic          *bool     `json:"is_public"`
	Sort              *int      `json:"sort"`
}

type AccountInput struct {
	PlanID *string `json:"plan_id"`
	Status *string `json:"status"`
}

type PublicPlans struct {
	SignupMode config.SignupMode `json:"signup_mode"`
	Plans      []store.Plan      `json:"plans"`
	Mail       bool              `json:"mail"`
	Providers  []string          `json:"providers"`
	TermsURL   string            `json:"terms_url,omitempty"`
	PrivacyURL string            `json:"privacy_url,omitempty"`
}

type AccountView struct {
	store.AccountRow
	Plan                   store.Plan `json:"plan"`
	NeedsEmailVerification bool       `json:"needs_email_verification"`
	HasPassword            bool       `json:"has_password"`
}

type EngineView struct {
	Engine string   `json:"engine"`
	Ready  bool     `json:"ready"`
	Voices []string `json:"voices"`
}

func (s *Service) savePlan(ctx context.Context, plan store.Plan, in PlanInput) (store.Plan, error) {
	wasDefault := plan.IsDefault
	set(&plan.Name, in.Name)
	set(&plan.Description, in.Description)
	set(&plan.PriceLabel, in.PriceLabel)
	set(&plan.MaxSites, in.MaxSites)
	set(&plan.CharsPerMonth, in.CharsPerMonth)
	set(&plan.MaxNewPostsPerDay, in.MaxNewPostsPerDay)
	set(&plan.Engines, in.Engines)
	set(&plan.IsDefault, in.IsDefault)
	set(&plan.IsPublic, in.IsPublic)
	set(&plan.Sort, in.Sort)
	switch {
	case !slugPattern.MatchString(plan.Slug):
		return plan, fail(Invalid, "slug must be lowercase letters, digits and dashes")
	case strings.TrimSpace(plan.Name) == "":
		return plan, fail(Invalid, "name is required")
	case plan.MaxSites < 0 || plan.CharsPerMonth < 0 || plan.MaxNewPostsPerDay < 0:
		return plan, fail(Invalid, "max_sites, chars_per_month and max_new_posts_per_day cannot be negative")
	case wasDefault && !plan.IsDefault:
		return plan, fail(Invalid, "there must be a default plan: make another plan the default instead")
	}
	for _, engine := range plan.Engines {
		if strings.TrimSpace(engine) == "" {
			return plan, fail(Invalid, "engines cannot contain an empty name")
		}
	}
	saved, _, err := s.DB.SavePlan(ctx, plan)
	return saved, err
}

func (s *Service) CreatePlan(ctx context.Context, in PlanInput) (store.Plan, error) {
	plan := store.Plan{IsPublic: true}
	set(&plan.Slug, in.Slug)
	if _, err := s.DB.PlanBySlug(ctx, plan.Slug); err == nil {
		return plan, fail(Conflict, "a plan with this slug exists")
	}
	return s.savePlan(ctx, plan, in)
}

func (s *Service) UpdatePlan(ctx context.Context, id string, in PlanInput) (store.Plan, error) {
	if err := checkID(id); err != nil {
		return store.Plan{}, err
	}
	plan, err := s.DB.PlanByID(ctx, id)
	if err != nil {
		return plan, lookup(err)
	}
	if in.Slug != nil && *in.Slug != plan.Slug {
		return plan, fail(Invalid, "slug cannot change")
	}
	return s.savePlan(ctx, plan, in)
}

func (s *Service) Plans(ctx context.Context) ([]store.Plan, error) {
	return s.DB.ListPlans(ctx, false)
}

func (s *Service) PublicPlans(ctx context.Context) (PublicPlans, error) {
	plans, err := s.DB.ListPlans(ctx, true)
	mode := s.Cfg.SignupMode
	if mode == "" {
		mode = config.SignupClosed
	}
	return PublicPlans{mode, plans, s.Mail != nil, s.LoginProviders(), s.Cfg.TermsURL, s.Cfg.PrivacyURL}, err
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
	return AccountView{row, plan, s.unverified(row.Account), row.PasswordHash != ""}, err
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
	if _, err := s.DB.PlanByID(ctx, planID); err != nil {
		return view, fail(Invalid, "plan_id is not a plan")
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
