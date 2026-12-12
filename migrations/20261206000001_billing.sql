-- +goose Up
ALTER TABLE plans
    ADD COLUMN price_cents integer,               -- desired price; USD minor units
    ADD COLUMN cashfree_plan_id text,             -- current synced plan (versioned id)
    ADD COLUMN cashfree_plan_price_cents integer; -- the price that plan bills

CREATE TABLE billing_subscriptions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL UNIQUE REFERENCES accounts ON DELETE CASCADE,  -- ONE row per account
    plan_id uuid NOT NULL REFERENCES plans,
    fallback_plan_id uuid REFERENCES plans,
    subscription_id text,                     -- LIVE mandate; written only by the ACTIVE swap
    pending_subscription_id text,             -- INCOMING checkout in flight
    pending_started_at timestamptz,
    pending_plan_id uuid REFERENCES plans,
    pending_price_cents integer,
    pending_phone text,
    pending_fcd timestamptz,
    cancel_retry_ids text[] NOT NULL DEFAULT '{}',  -- mandates awaiting confirmed cancellation
    cf_subscription_id text,
    price_cents integer,                      -- SNAPSHOT: what this mandate bills
    phone text,
    status text NOT NULL,                     -- granted|trial|pending_auth|active|paused|past_due|canceled|expired|ended|revoked
    trial_ends_at timestamptz,                -- NULL = never trialed (trial eligibility)
    current_period_end timestamptz,           -- TRUTHFUL paid-through; written only by CHARGE
    provisional_until timestamptz,            -- internal, FCD-anchored; guard's active rule only
    mandate_charged_at timestamptz,           -- PER-MANDATE: reset at swap; set on each CHARGE
    live_event_at timestamptz,                -- watermark: events for subscription_id
    pending_event_at timestamptz,             -- watermark: events for pending_subscription_id
    reconciled_at timestamptz,                -- last confirming reconcile (backoff)
    canceled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX billing_subscriptions_sid
    ON billing_subscriptions (subscription_id) WHERE subscription_id IS NOT NULL;
CREATE INDEX billing_subscriptions_pending
    ON billing_subscriptions (pending_subscription_id) WHERE pending_subscription_id IS NOT NULL;
CREATE INDEX billing_subscriptions_retry
    ON billing_subscriptions USING GIN (cancel_retry_ids);   -- webhook id lookup, not array scans

CREATE TABLE billing_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    dedupe_key text NOT NULL UNIQUE,          -- status: "<type>:<sub id>:<status>:<event_time>"
                                               -- payments: "<type>:<cf_payment_id>" (no event_time)
    account_id uuid,                          -- resolved at insert (row, or the pp-<uuid>- prefix)
    payload jsonb NOT NULL,
    applied boolean NOT NULL DEFAULT true,
    received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX billing_events_account ON billing_events (account_id);

CREATE TABLE billing_alerts (                 -- operator to-dos; SURVIVES account deletion
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text NOT NULL,                       -- 'double_charge' | 'deletion_orphan'
    account_id uuid,                          -- plain uuid, NO FK (orphans outlive the row)
    subscription_id text,
    payment_id text,
    amount_cents integer,
    detail jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz                   -- NULL = open; POST /admin/billing/alerts/:id/resolve
);
CREATE INDEX billing_alerts_open ON billing_alerts (resolved_at) WHERE resolved_at IS NULL;

-- +goose Down
DROP INDEX billing_events_account;
DROP INDEX billing_subscriptions_retry;
DROP INDEX billing_subscriptions_pending;
DROP INDEX billing_alerts_open;
DROP TABLE billing_alerts;
DROP TABLE billing_events;
DROP TABLE billing_subscriptions;
ALTER TABLE plans DROP COLUMN cashfree_plan_price_cents, DROP COLUMN cashfree_plan_id, DROP COLUMN price_cents;
