-- Phase 9: subscriptions & control plane. Packages are bundles a platform admin
-- assembles from the feature catalog; a venue's subscription points at one
-- package and decides which optional features it may use. Core features are
-- implicit (never stored). The package_features join is the admin's toggle
-- surface: one row = one feature in one package, so adding, removing and moving
-- a feature between packages are single-row operations.

-- Packages: named bundles with quotas and pricing. key is the stable handle
-- (starter|pro|ultimate by default, but fully admin-editable).
CREATE TABLE packages (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    key           TEXT NOT NULL,
    name          TEXT NOT NULL,
    description   TEXT NOT NULL DEFAULT '',
    tier_rank     INT NOT NULL DEFAULT 0, -- orders upgrade/downgrade (low = cheaper)
    monthly_cents BIGINT NOT NULL DEFAULT 0,
    annual_cents  BIGINT NOT NULL DEFAULT 0,
    is_default    BOOLEAN NOT NULL DEFAULT false,
    active        BOOLEAN NOT NULL DEFAULT true,
    quotas        JSONB NOT NULL DEFAULT '{}'::jsonb, -- {"stations":6,"staff":25,...}; absent/-1 = unlimited
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
CREATE UNIQUE INDEX idx_packages_key ON packages (lower(key)) WHERE deleted_at IS NULL;

-- The feature-in-package rows. Each row is one optional feature granted by one
-- package. Toggling a feature on/off for a package is an insert/delete here;
-- moving it between packages is a delete + insert in one transaction.
CREATE TABLE package_features (
    package_id UUID NOT NULL REFERENCES packages (id) ON DELETE CASCADE,
    feature    TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (package_id, feature)
);

-- One subscription per venue. grants/revokes are the per-venue override layer:
-- an admin can hand a single feature to one venue, or pull one, without editing
-- the shared package. state + grace_until drive whether optional features apply.
CREATE TABLE subscriptions (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id           UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    package_id         UUID NOT NULL REFERENCES packages (id),
    state              TEXT NOT NULL DEFAULT 'trialing', -- trialing|active|past_due|canceled
    billing_cycle      TEXT NOT NULL DEFAULT 'monthly',  -- monthly|annual
    trial_ends_at      TIMESTAMPTZ,
    current_period_end TIMESTAMPTZ,
    grace_until        TIMESTAMPTZ, -- past_due keeps optional features until this lapses
    canceled_at        TIMESTAMPTZ,
    provider           TEXT NOT NULL DEFAULT 'manual',   -- billing provider (pluggable)
    provider_ref       TEXT NOT NULL DEFAULT '',
    grants             JSONB NOT NULL DEFAULT '[]'::jsonb, -- extra features for this venue
    revokes            JSONB NOT NULL DEFAULT '[]'::jsonb, -- features pulled from this venue
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_subscriptions_venue ON subscriptions (venue_id);
CREATE INDEX idx_subscriptions_package ON subscriptions (package_id);

-- Control-plane record for a venue's dedicated (isolated) deployment. V1 tracks
-- the state only; the infra automation that acts on it is deferred.
CREATE TABLE venue_provisioning (
    venue_id     UUID PRIMARY KEY REFERENCES venues (id) ON DELETE CASCADE,
    status       TEXT NOT NULL DEFAULT 'none', -- none|requested|in_progress|active|failed
    notes        TEXT NOT NULL DEFAULT '',
    requested_at TIMESTAMPTZ,
    activated_at TIMESTAMPTZ,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
