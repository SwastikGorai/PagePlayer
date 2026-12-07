package service

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"slices"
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

	verifyTTL       = 24 * time.Hour
	resetTTL        = time.Hour
	operatorLinkTTL = 24 * time.Hour
)

var (
	errCredentials = fail(Unauthorized, "wrong email or password")
	errSignedOut   = fail(Unauthorized, "sign in first")
	errLink        = fail(Invalid, "this link was already used or has expired; ask for a new one")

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
	case slices.Contains(s.Cfg.BlockedEmailDomains, email[strings.LastIndex(email, "@")+1:]):
		return store.Account{}, "", fail(Invalid, "sign-ups from this email domain are not accepted")
	case len(password) < minPasswordLen || len(password) > maxPasswordLen:
		return store.Account{}, "", fail(Invalid, "password must be 10 to 72 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return store.Account{}, "", err
	}
	account, err := s.DB.CreateAccount(ctx, email, string(hash), status)
	if s.Mail != nil {
		return store.Account{}, "", s.signupMail(ctx, account, err, email)
	}
	if errors.Is(err, store.ErrNoRow) {
		return store.Account{}, "", fail(Conflict, "an account with this email exists")
	}
	if err != nil {
		return store.Account{}, "", err
	}
	token, err := s.newSession(ctx, account.ID)
	return account, token, err
}

func (s *Service) signupMail(ctx context.Context, account store.Account, err error, email string) error {
	if err == nil {
		return s.sendVerify(ctx, account)
	}
	if !errors.Is(err, store.ErrNoRow) {
		return err
	}
	return s.Mail.Send(ctx, email, "You already have an account",
		"Someone tried to sign up with this email address, which already has an account.\n\n"+
			"Log in or reset your password here:\n"+s.appURL()+"\n\nIf this was not you, ignore this mail.")
}

func (s *Service) unverified(account store.Account) bool {
	return s.Mail != nil && account.EmailVerifiedAt == nil
}

func (s *Service) appURL() string {
	return strings.TrimRight(s.Cfg.PublicBaseURL, "/") + "/app/"
}

func (s *Service) link(ctx context.Context, accountID, kind string, ttl time.Duration) (string, error) {
	token := randomHex(32)
	err := s.DB.CreateToken(ctx, hashSecret(token), accountID, kind, time.Now().Add(ttl))
	return s.appURL() + "#/" + kind + "/" + token, err
}

func (s *Service) sendVerify(ctx context.Context, account store.Account) error {
	url, err := s.link(ctx, account.ID, store.TokenVerify, verifyTTL)
	if err != nil {
		return err
	}
	return s.Mail.Send(ctx, account.Email, "Confirm your email address",
		"Open this link to confirm your email address:\n\n"+url+
			"\n\nIt works once, for 24 hours. If you did not sign up, ignore this mail.")
}

func (s *Service) ResendVerification(ctx context.Context, account store.Account) error {
	if !s.unverified(account) {
		return fail(Invalid, "this email address needs no confirmation")
	}
	return s.sendVerify(ctx, account)
}

func (s *Service) VerifyEmail(ctx context.Context, token string) error {
	accountID, err := s.DB.UseToken(ctx, hashSecret(token), store.TokenVerify)
	if errors.Is(err, store.ErrNoRow) {
		return errLink
	}
	if err != nil {
		return err
	}
	return s.DB.MarkEmailVerified(ctx, accountID)
}

func (s *Service) Forgot(email string) {
	if s.Mail == nil {
		return
	}
	email, ok := normalizeEmail(email)
	if !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		account, err := s.DB.AccountByEmail(ctx, email)
		if errors.Is(err, store.ErrNoRow) {
			return
		}
		var url string
		if err == nil {
			url, err = s.link(ctx, account.ID, store.TokenReset, resetTTL)
		}
		if err == nil {
			err = s.Mail.Send(ctx, email, "Reset your password",
				"Open this link to choose a new password:\n\n"+url+
					"\n\nIt works once, for one hour. If you did not ask for this, ignore this mail.")
		}
		if err != nil {
			slog.Error("password reset mail failed", "error", err)
		}
	}()
}

func (s *Service) ResetLink(ctx context.Context, accountID string) (string, error) {
	if err := checkID(accountID); err != nil {
		return "", err
	}
	if _, err := s.DB.AccountByID(ctx, accountID); err != nil {
		return "", lookup(err)
	}
	return s.link(ctx, accountID, store.TokenReset, operatorLinkTTL)
}

func (s *Service) ResetPassword(ctx context.Context, token, password string) error {
	if len(password) < minPasswordLen || len(password) > maxPasswordLen {
		return fail(Invalid, "password must be 10 to 72 characters")
	}
	accountID, err := s.DB.UseToken(ctx, hashSecret(token), store.TokenReset)
	if errors.Is(err, store.ErrNoRow) {
		return errLink
	}
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return err
	}
	if err := s.DB.SetPassword(ctx, accountID, string(hash), ""); err != nil {
		return err
	}
	return s.DB.MarkEmailVerified(ctx, accountID)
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
	row, err := s.DB.BillingRowByAccount(ctx, id)
	if err != nil && !errors.Is(err, store.ErrNoRow) {
		return err
	}
	if err == nil && billingMandateLive(row) {
		return fail(Conflict, "this account has a live subscription — cancel it before deleting the account")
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

// A mandate Cashfree may still charge: the live subscription, an unfinished
// checkout, or a cancellation still owed on the retry list. Terminal rows keep
// no charge path. The full cancel-on-delete flow lands in Phase 5.
func billingMandateLive(row store.BillingRow) bool {
	if row.PendingSubscriptionID != nil || len(row.CancelRetryIDs) > 0 {
		return true
	}
	if row.SubscriptionID == nil {
		return false
	}
	switch row.Status {
	case store.BillingCanceled, store.BillingExpired, store.BillingEnded, store.BillingRevoked:
		return false
	}
	return true
}

func (s *Service) DeleteOwnAccount(ctx context.Context, account store.Account, password string) error {
	if account.PasswordHash != "" && bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(password)) != nil {
		return fail(Invalid, "wrong password")
	}
	return s.DeleteAccount(ctx, account.ID)
}

func (s *Service) ChangePassword(ctx context.Context, account store.Account, token, current, replacement string) error {
	switch {
	case account.PasswordHash != "" && bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(current)) != nil:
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
