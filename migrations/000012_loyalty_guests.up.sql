-- Phase 7: loyalty & guest lifecycle. Per-venue guest profiles, owner-configured
-- loyalty programs and promotions (discounts), a rewards/points ledger, per-guest
-- program progress (stamps), and per-venue lifecycle settings. Everything is
-- config-driven and tenant-scoped; nothing about a program is hardcoded.

-- Per-venue guest profiles. Guests are captured on explicit opt-in, are strictly
-- per-venue, and carry the stats the lifecycle + loyalty engines run on.
CREATE TABLE guests (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id           UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    name               TEXT NOT NULL DEFAULT '',
    email              TEXT NOT NULL DEFAULT '',
    phone              TEXT NOT NULL DEFAULT '',
    birthday           DATE,
    email_opt_in       BOOLEAN NOT NULL DEFAULT false,
    sms_opt_in         BOOLEAN NOT NULL DEFAULT false,
    visit_count        INT NOT NULL DEFAULT 0,
    total_spent_cents  BIGINT NOT NULL DEFAULT 0,
    points_balance     INT NOT NULL DEFAULT 0,
    tier               TEXT NOT NULL DEFAULT '',
    stage              TEXT NOT NULL DEFAULT 'prospect',
    first_visit_at     TIMESTAMPTZ,
    last_visit_at      TIMESTAMPTZ,
    welcome_sent_at    TIMESTAMPTZ,
    winback_sent_at    TIMESTAMPTZ,
    last_birthday_year INT NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at         TIMESTAMPTZ
);
CREATE INDEX idx_guests_venue ON guests (venue_id);
CREATE INDEX idx_guests_venue_stage ON guests (venue_id, stage);
CREATE INDEX idx_guests_last_visit ON guests (venue_id, last_visit_at);
CREATE UNIQUE INDEX idx_guests_venue_email ON guests (venue_id, lower(email)) WHERE email <> '';
CREATE UNIQUE INDEX idx_guests_venue_phone ON guests (venue_id, phone) WHERE phone <> '';

-- Owner-configured loyalty programs. The config column holds the type-specific
-- knobs (earn rate, stamp threshold, tiers, …), so owners encode their own math
-- without any code change. active + the schedule decide when a program applies.
CREATE TABLE loyalty_programs (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id    UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    type        TEXT NOT NULL, -- points|stamp|tier|birthday|welcome|referral|happy_hour|occasion
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    active      BOOLEAN NOT NULL DEFAULT true,
    config      JSONB NOT NULL DEFAULT '{}'::jsonb,
    starts_at   TIMESTAMPTZ,
    ends_at     TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);
CREATE INDEX idx_loyalty_programs_venue ON loyalty_programs (venue_id);
CREATE INDEX idx_loyalty_programs_active ON loyalty_programs (venue_id, type, active);

-- Promotions (discounts & coupons). Applied to an invoice: percent (with a cap)
-- or fixed amount, gated by a minimum spend, a window, and usage caps.
CREATE TABLE promotions (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id           UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    code               TEXT NOT NULL DEFAULT '', -- '' = automatic (no code needed)
    kind               TEXT NOT NULL DEFAULT 'percent', -- percent|amount
    percent_bps        INT NOT NULL DEFAULT 0,  -- basis points (500 = 5%)
    amount_cents       BIGINT NOT NULL DEFAULT 0,
    min_spend_cents    BIGINT NOT NULL DEFAULT 0,
    max_discount_cents BIGINT NOT NULL DEFAULT 0, -- 0 = uncapped (percent cap)
    active             BOOLEAN NOT NULL DEFAULT true,
    auto_apply         BOOLEAN NOT NULL DEFAULT false,
    usage_limit        INT NOT NULL DEFAULT 0,  -- 0 = unlimited total
    per_guest_limit    INT NOT NULL DEFAULT 0,  -- 0 = unlimited per guest
    used_count         INT NOT NULL DEFAULT 0,
    starts_at          TIMESTAMPTZ,
    ends_at            TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at         TIMESTAMPTZ
);
CREATE INDEX idx_promotions_venue ON promotions (venue_id);
CREATE UNIQUE INDEX idx_promotions_venue_code ON promotions (venue_id, lower(code)) WHERE code <> '';

-- Redemptions of a promotion, for enforcing usage and per-guest caps.
CREATE TABLE promotion_redemptions (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id      UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    promotion_id  UUID NOT NULL REFERENCES promotions (id) ON DELETE CASCADE,
    guest_id      UUID REFERENCES guests (id) ON DELETE SET NULL,
    invoice_id    UUID REFERENCES invoices (id) ON DELETE SET NULL,
    amount_cents  BIGINT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_promo_redemptions_promo ON promotion_redemptions (promotion_id);
CREATE INDEX idx_promo_redemptions_guest ON promotion_redemptions (guest_id);

-- The rewards/points ledger: an append-only record of every loyalty event. The
-- guest's points_balance is the running sum of points_delta, maintained in the
-- same transaction that appends the entry.
CREATE TABLE guest_rewards (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id    UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    guest_id    UUID NOT NULL REFERENCES guests (id) ON DELETE CASCADE,
    program_id  UUID REFERENCES loyalty_programs (id) ON DELETE SET NULL,
    kind        TEXT NOT NULL, -- points_earned|points_redeemed|stamp|reward_granted|tier_changed|promotion
    points_delta INT NOT NULL DEFAULT 0,
    description TEXT NOT NULL DEFAULT '',
    invoice_id  UUID REFERENCES invoices (id) ON DELETE SET NULL,
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_guest_rewards_guest ON guest_rewards (guest_id);
CREATE INDEX idx_guest_rewards_venue ON guest_rewards (venue_id);

-- Per-guest, per-program progress counter (stamp cards; rolling tallies).
CREATE TABLE guest_program_progress (
    venue_id   UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    guest_id   UUID NOT NULL REFERENCES guests (id) ON DELETE CASCADE,
    program_id UUID NOT NULL REFERENCES loyalty_programs (id) ON DELETE CASCADE,
    counter    INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (guest_id, program_id)
);

-- Per-venue lifecycle settings: the owner-tunable thresholds the stage classifier
-- and the journey jobs use. One row per venue; defaults applied when absent.
CREATE TABLE venue_loyalty_settings (
    venue_id   UUID PRIMARY KEY REFERENCES venues (id) ON DELETE CASCADE,
    config     JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
