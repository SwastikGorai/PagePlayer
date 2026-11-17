-- +goose Up
ALTER TABLE accounts ADD COLUMN email_verified_at timestamptz;

CREATE TABLE account_tokens (
    token_hash text PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('verify', 'reset')),
    expires_at timestamptz NOT NULL
);

CREATE INDEX account_tokens_account ON account_tokens (account_id, kind);

-- +goose Down
DROP TABLE account_tokens;
ALTER TABLE accounts DROP COLUMN email_verified_at;
