-- +goose Up
CREATE TABLE accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('pending', 'active', 'suspended')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    token_hash text PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sessions_expires ON sessions (expires_at);

ALTER TABLE sites ADD COLUMN account_id uuid REFERENCES accounts ON DELETE RESTRICT;
CREATE INDEX sites_account ON sites (account_id) WHERE account_id IS NOT NULL;

-- +goose Down
DROP INDEX sites_account;
ALTER TABLE sites DROP COLUMN account_id;
DROP TABLE sessions;
DROP TABLE accounts;
