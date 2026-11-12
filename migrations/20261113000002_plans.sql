-- +goose Up
CREATE TABLE plans (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug text NOT NULL UNIQUE,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    price_label text NOT NULL DEFAULT '',
    max_sites integer NOT NULL DEFAULT 0 CHECK (max_sites >= 0),
    chars_per_month bigint NOT NULL DEFAULT 0 CHECK (chars_per_month >= 0),
    max_new_posts_per_day integer NOT NULL DEFAULT 0 CHECK (max_new_posts_per_day >= 0),
    engines text[] NOT NULL DEFAULT '{}',
    is_default boolean NOT NULL DEFAULT false,
    is_public boolean NOT NULL DEFAULT true,
    sort integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX plans_one_default ON plans (is_default) WHERE is_default;

INSERT INTO plans (slug, name, max_sites, chars_per_month, max_new_posts_per_day, engines, is_default)
VALUES ('free', 'Free', 1, 200000, 20, '{kokoro}', true);

ALTER TABLE accounts ADD COLUMN plan_id uuid REFERENCES plans ON DELETE RESTRICT;
UPDATE accounts SET plan_id = (SELECT id FROM plans WHERE is_default);
ALTER TABLE accounts ALTER COLUMN plan_id SET NOT NULL;

CREATE TABLE account_usage (
    account_id uuid NOT NULL REFERENCES accounts ON DELETE CASCADE,
    day date NOT NULL,
    chars bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (account_id, day)
);

-- +goose Down
DROP TABLE account_usage;
ALTER TABLE accounts DROP COLUMN plan_id;
DROP TABLE plans;
