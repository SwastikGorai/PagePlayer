package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/SwastikGorai/PagePlayer/internal/config"
	"github.com/SwastikGorai/PagePlayer/internal/store"
)

const (
	bcryptCost     = 12
	minPasswordLen = 10
	maxPasswordLen = 72
	maxEmailLen    = 254
)

var (
	errCredentials = fail(Unauthorized, "wrong email or password")
	errSignedOut   = fail(Unauthorized, "sign in first")

	dummyHash = sync.OnceValue(func() []byte {
		h, _ := bcrypt.GenerateFromPassword([]byte("no such account"), bcryptCost)
		return h
	})
)

func normalizeEmail(email string) (string, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	addr, err := mail.ParseAddress(email)
	return email, err == nil && addr.Address == email && len(email) <= maxEmailLen
}

func (s *Service) Signup(ctx context.Context, email, password string) (store.Account, string, error) {
	status := store.AccountActive
	switch s.Cfg.SignupMode {
	case config.SignupOpen:
	case config.SignupApproval:
		status = store.AccountPending
	default:
		return store.Account{}, "", fail(Forbidden, "signups are closed on this instance")
	}
	email, ok := normalizeEmail(email)
	switch {
	case !ok:
		return store.Account{}, "", fail(Invalid, "email must be a plain email address")
	case len(password) < minPasswordLen || len(password) > maxPasswordLen:
		return store.Account{}, "", fail(Invalid, "password must be 10 to 72 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return store.Account{}, "", err
	}
	account, err := s.DB.CreateAccount(ctx, email, string(hash), status)
	if errors.Is(err, store.ErrNoRow) {
		return store.Account{}, "", fail(Conflict, "an account with this email exists")
	}
	if err != nil {
		return store.Account{}, "", err
	}
	token, err := s.newSession(ctx, account.ID)
	return account, token, err
}

func (s *Service) Login(ctx context.Context, email, password string) (store.Account, string, error) {
	email, _ = normalizeEmail(email)
	account, err := s.DB.AccountByEmail(ctx, email)
	hash := dummyHash()
	if err == nil {
		hash = []byte(account.PasswordHash)
	} else if !errors.Is(err, store.ErrNoRow) {
		return store.Account{}, "", err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || err != nil {
		return store.Account{}, "", errCredentials
	}
	token, err := s.newSession(ctx, account.ID)
	return account, token, err
}

func (s *Service) newSession(ctx context.Context, accountID string) (string, error) {
	token := randomHex(32)
	return token, s.DB.CreateSession(ctx, hashSecret(token), accountID, time.Now().Add(s.Cfg.SessionTTL))
}

func (s *Service) Logout(ctx context.Context, token string) error {
	return s.DB.DeleteSession(ctx, hashSecret(token))
}

func (s *Service) DeleteAccount(ctx context.Context, id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	sites, err := s.DB.ListSitesByAccount(ctx, id)
	if err != nil {
		return err
	}
	for _, site := range sites {
		if err := s.DeleteSite(ctx, site.ID); err != nil {
			return err
		}
	}
	return lookup(s.DB.DeleteAccount(ctx, id))
}

func (s *Service) DeleteOwnAccount(ctx context.Context, account store.Account, password string) error {
	if bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(password)) != nil {
		return fail(Invalid, "wrong password")
	}
	return s.DeleteAccount(ctx, account.ID)
}

func (s *Service) ChangePassword(ctx context.Context, account store.Account, token, current, replacement string) error {
	switch {
	case bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(current)) != nil:
		return fail(Invalid, "wrong password")
	case len(replacement) < minPasswordLen || len(replacement) > maxPasswordLen:
		return fail(Invalid, "password must be 10 to 72 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(replacement), bcryptCost)
	if err != nil {
		return err
	}
	return s.DB.SetPassword(ctx, account.ID, string(hash), hashSecret(token))
}

func (s *Service) Account(ctx context.Context, token string) (store.Account, error) {
	if token == "" {
		return store.Account{}, errSignedOut
	}
	account, err := s.DB.AccountBySession(ctx, hashSecret(token))
	if errors.Is(err, store.ErrNoRow) {
		return store.Account{}, errSignedOut
	}
	return account, err
}
