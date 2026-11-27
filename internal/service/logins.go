package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

func (s *Service) LoginProviders() []string {
	names := make([]string, 0, len(s.Logins))
	for name := range s.Logins {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (s *Service) ProviderLogin(ctx context.Context, provider, subject, verifiedEmail string) (store.Account, string, error) {
	account, err := s.DB.AccountByIdentity(ctx, provider, subject)
	if errors.Is(err, store.ErrNoRow) {
		account, err = s.linkProvider(ctx, provider, subject, verifiedEmail)
	}
	if err != nil {
		return store.Account{}, "", err
	}
	token, err := s.newSession(ctx, account.ID)
	return account, token, err
}

func (s *Service) linkProvider(ctx context.Context, provider, subject, verifiedEmail string) (store.Account, error) {
	email, ok := normalizeEmail(verifiedEmail)
	if !ok {
		return store.Account{}, fail(Invalid, "the provider gave no verified email address")
	}
	account, err := s.DB.AccountByEmail(ctx, email)
	switch {
	case errors.Is(err, store.ErrNoRow):
		account, err = s.createProviderAccount(ctx, email)
	case err == nil && account.EmailVerifiedAt == nil:
		err = s.DB.SetPassword(ctx, account.ID, "", "")
	}
	if err != nil {
		return store.Account{}, err
	}
	if err := s.DB.MarkEmailVerified(ctx, account.ID); err != nil {
		return store.Account{}, err
	}
	if err := s.DB.LinkIdentity(ctx, provider, subject, account.ID); err != nil {
		return store.Account{}, err
	}
	return account, nil
}

func (s *Service) createProviderAccount(ctx context.Context, email string) (store.Account, error) {
	status := store.AccountActive
	switch s.Cfg.SignupMode {
	case config.SignupOpen:
	case config.SignupApproval:
		status = store.AccountPending
	default:
		return store.Account{}, fail(Forbidden, "signups are closed on this instance")
	}
	if slices.Contains(s.Cfg.BlockedEmailDomains, email[strings.LastIndex(email, "@")+1:]) {
		return store.Account{}, fail(Invalid, "sign-ups from this email domain are not accepted")
	}
	account, err := s.DB.CreateAccount(ctx, email, "", status)
	if errors.Is(err, store.ErrNoRow) {
		return store.Account{}, fail(Conflict, "an account with this email was just created; try again")
	}
	return account, err
}
