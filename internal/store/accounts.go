package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	AccountPending   = "pending"
	AccountActive    = "active"
	AccountSuspended = "suspended"
)

type Account struct {
	ID           string    `db:"id" json:"id"`
	Email        string    `db:"email" json:"email"`
	PasswordHash string    `db:"password_hash" json:"-"`
	Status       string    `db:"status" json:"status"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	PlanID       string    `db:"plan_id" json:"plan_id"`

	EmailVerifiedAt *time.Time `db:"email_verified_at" json:"email_verified_at"`
	ServedAt        *time.Time `db:"served_at" json:"-"`
}

const (
	TokenVerify = "verify"
	TokenReset  = "reset"
)

func (db *DB) CreateAccount(ctx context.Context, email, passwordHash, status string) (Account, error) {
	return one[Account](ctx, db, `
		INSERT INTO accounts (email, password_hash, status, plan_id)
		VALUES ($1, $2, $3, (SELECT id FROM plans WHERE is_default))
		ON CONFLICT (email) DO NOTHING RETURNING *`, email, passwordHash, status)
}

func (db *DB) AccountByEmail(ctx context.Context, email string) (Account, error) {
	return one[Account](ctx, db, `SELECT * FROM accounts WHERE email = $1`, email)
}

func (db *DB) AccountByID(ctx context.Context, id string) (Account, error) {
	return one[Account](ctx, db, `SELECT * FROM accounts WHERE id = $1`, id)
}

func (db *DB) DeleteAccount(ctx context.Context, id string) error {
	return db.exec(ctx, `DELETE FROM accounts WHERE id = $1`, id)
}

func (db *DB) SetPassword(ctx context.Context, accountID, passwordHash, keepTokenHash string) error {
	if err := db.exec(ctx, `UPDATE accounts SET password_hash = $2 WHERE id = $1`, accountID, passwordHash); err != nil {
		return err
	}
	_, err := db.Pool.Exec(ctx, `DELETE FROM sessions WHERE account_id = $1 AND token_hash <> $2`, accountID, keepTokenHash)
	return err
}

func (db *DB) MarkEmailVerified(ctx context.Context, accountID string) error {
	_, err := db.Pool.Exec(ctx, `UPDATE accounts SET email_verified_at = COALESCE(email_verified_at, now()) WHERE id = $1`, accountID)
	return err
}

func (db *DB) CreateToken(ctx context.Context, tokenHash, accountID, kind string, expires time.Time) error {
	if _, err := db.Pool.Exec(ctx, `DELETE FROM account_tokens WHERE account_id = $1 AND kind = $2`, accountID, kind); err != nil {
		return err
	}
	return db.exec(ctx, `INSERT INTO account_tokens (token_hash, account_id, kind, expires_at) VALUES ($1, $2, $3, $4)`, tokenHash, accountID, kind, expires)
}

func (db *DB) UseToken(ctx context.Context, tokenHash, kind string) (string, error) {
	var accountID string
	err := db.Pool.QueryRow(ctx, `
		DELETE FROM account_tokens WHERE token_hash = $1 AND kind = $2 AND expires_at > now()
		RETURNING account_id::text`, tokenHash, kind).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoRow
	}
	return accountID, err
}

func (db *DB) CreateSession(ctx context.Context, tokenHash, accountID string, expires time.Time) error {
	return db.exec(ctx, `INSERT INTO sessions (token_hash, account_id, expires_at) VALUES ($1, $2, $3)`, tokenHash, accountID, expires)
}

func (db *DB) AccountBySession(ctx context.Context, tokenHash string) (Account, error) {
	return one[Account](ctx, db, `
		SELECT a.* FROM accounts a JOIN sessions s ON s.account_id = a.id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, tokenHash)
}

func (db *DB) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := db.Pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}

func (db *DB) DeleteExpiredSessions(ctx context.Context) error {
	if _, err := db.Pool.Exec(ctx, `DELETE FROM account_tokens WHERE expires_at <= now()`); err != nil {
		return err
	}
	_, err := db.Pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	return err
}

func (db *DB) CountSitesByAccount(ctx context.Context, accountID string) (int, error) {
	var n int
	err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sites WHERE account_id = $1`, accountID).Scan(&n)
	return n, err
}

func (db *DB) ListSitesByAccount(ctx context.Context, accountID string) ([]Site, error) {
	return many[Site](ctx, db, `SELECT * FROM sites WHERE account_id = $1 ORDER BY created_at`, accountID)
}

func (db *DB) AccountByIdentity(ctx context.Context, provider, subject string) (Account, error) {
	return one[Account](ctx, db, `
		SELECT a.* FROM accounts a JOIN account_identities i ON i.account_id = a.id
		WHERE i.provider = $1 AND i.subject = $2`, provider, subject)
}

func (db *DB) LinkIdentity(ctx context.Context, provider, subject, accountID string) error {
	_, err := db.Pool.Exec(ctx, `
		INSERT INTO account_identities (provider, subject, account_id) VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, provider, subject, accountID)
	return err
}
