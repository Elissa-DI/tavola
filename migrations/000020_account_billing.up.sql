-- Account self-service and venue-paid subscriptions.

-- A requested change of sign-in address. The new address replaces the old one
-- only when the link sent to it is opened, so there is one open request a user.
CREATE TABLE IF NOT EXISTS email_change_requests (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    new_email  TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- What the venue paid for the running period (the basis for upgrade credit), and
-- a downgrade that waits for that period to end.
ALTER TABLE subscriptions
    ADD COLUMN IF NOT EXISTS current_period_start      TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS current_period_paid_cents BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS pending_package_id        UUID REFERENCES packages (id),
    ADD COLUMN IF NOT EXISTS pending_billing_cycle     TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS pending_change_at         TIMESTAMPTZ;

-- One row per checkout. Prices, credit and period are fixed by the server when
-- the checkout starts. from_* records the plan the quote was based on, so a
-- confirmation is refused if the plan has moved since.
CREATE TABLE IF NOT EXISTS subscription_payments (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id           UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    package_id         UUID NOT NULL REFERENCES packages (id),
    package_name       TEXT NOT NULL,
    billing_cycle      TEXT NOT NULL,             -- monthly|annual
    kind               TEXT NOT NULL,             -- new|renewal|upgrade
    status             TEXT NOT NULL DEFAULT 'pending', -- pending|processing|succeeded|failed|expired
    provider           TEXT NOT NULL,
    provider_ref       TEXT NOT NULL DEFAULT '',
    is_test            BOOLEAN NOT NULL DEFAULT false,
    method             TEXT NOT NULL DEFAULT '',  -- mobile_money|card
    currency           TEXT NOT NULL,
    price_cents        BIGINT NOT NULL CHECK (price_cents > 0),
    credit_cents       BIGINT NOT NULL DEFAULT 0 CHECK (credit_cents >= 0),
    amount_cents       BIGINT NOT NULL CHECK (amount_cents > 0),
    period_start       TIMESTAMPTZ NOT NULL,
    period_end         TIMESTAMPTZ NOT NULL,
    from_package_id    UUID REFERENCES packages (id),
    from_billing_cycle TEXT NOT NULL DEFAULT '',
    from_state         TEXT NOT NULL DEFAULT '',
    from_period_end    TIMESTAMPTZ,
    idempotency_key    TEXT NOT NULL,
    error              TEXT NOT NULL DEFAULT '',
    created_by         UUID REFERENCES users (id) ON DELETE SET NULL,
    expires_at         TIMESTAMPTZ NOT NULL,
    processing_at      TIMESTAMPTZ,
    paid_at            TIMESTAMPTZ,
    notified_at        TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (venue_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_subscription_payments_venue
    ON subscription_payments (venue_id, created_at DESC);
-- A venue can have one charge in flight, whatever tab or person started it.
CREATE UNIQUE INDEX IF NOT EXISTS idx_subscription_payments_processing
    ON subscription_payments (venue_id) WHERE status = 'processing';

-- Paying for the plan belongs to the Owner role.
INSERT INTO permissions (code, description)
VALUES ('subscription.manage', 'Manage subscription and billing')
ON CONFLICT (code) DO NOTHING;
INSERT INTO role_permissions (role_id, permission_code)
SELECT id, 'subscription.manage' FROM roles WHERE is_system AND name = 'Owner'
ON CONFLICT DO NOTHING;
