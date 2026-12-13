-- Phase 4: service stations, structured menu, and bookable spaces (tables/rooms).

-- Stations: a service point a menu item routes to (Kitchen, Inside Bar, ...).
CREATE TABLE stations (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id   UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    kind       TEXT NOT NULL DEFAULT 'other', -- kitchen | bar | other
    sort_order INT  NOT NULL DEFAULT 0,
    active     BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);
CREATE INDEX idx_stations_venue ON stations (venue_id);
CREATE INDEX idx_stations_deleted_at ON stations (deleted_at);

-- Menu categories.
CREATE TABLE menu_categories (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id    UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    sort_order  INT  NOT NULL DEFAULT 0,
    active      BOOLEAN NOT NULL DEFAULT true,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);
CREATE INDEX idx_menu_categories_venue ON menu_categories (venue_id);
CREATE INDEX idx_menu_categories_deleted_at ON menu_categories (deleted_at);

-- Menu items. Each item may route to a station (nullable: set-null on station drop).
CREATE TABLE menu_items (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id     UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    category_id  UUID NOT NULL REFERENCES menu_categories (id) ON DELETE CASCADE,
    station_id   UUID REFERENCES stations (id) ON DELETE SET NULL,
    name         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    price_cents  BIGINT NOT NULL DEFAULT 0,       -- money as integer minor units
    currency     TEXT NOT NULL DEFAULT 'USD',
    available    BOOLEAN NOT NULL DEFAULT true,   -- false = hidden from the live menu
    dietary_tags TEXT[] NOT NULL DEFAULT '{}',    -- e.g. vegan, gluten_free
    allergens    TEXT[] NOT NULL DEFAULT '{}',
    image_url    TEXT NOT NULL DEFAULT '',
    sort_order   INT  NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at   TIMESTAMPTZ
);
CREATE INDEX idx_menu_items_venue ON menu_items (venue_id);
CREATE INDEX idx_menu_items_category ON menu_items (category_id);
CREATE INDEX idx_menu_items_deleted_at ON menu_items (deleted_at);

-- Item variants (e.g. Small / Large). price_cents is the absolute price for the variant.
CREATE TABLE menu_variants (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id     UUID NOT NULL REFERENCES menu_items (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    price_cents BIGINT NOT NULL DEFAULT 0,
    sort_order  INT  NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_menu_variants_item ON menu_variants (item_id);

-- Modifier groups on an item (e.g. "Choose a sauce", min/max selectable).
CREATE TABLE menu_modifier_groups (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id    UUID NOT NULL REFERENCES menu_items (id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    min_select INT  NOT NULL DEFAULT 0,
    max_select INT  NOT NULL DEFAULT 1,
    required   BOOLEAN NOT NULL DEFAULT false,
    sort_order INT  NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_menu_modifier_groups_item ON menu_modifier_groups (item_id);

-- Individual modifiers within a group (e.g. "Extra cheese +50c").
CREATE TABLE menu_modifiers (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id    UUID NOT NULL REFERENCES menu_modifier_groups (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    price_cents BIGINT NOT NULL DEFAULT 0,
    sort_order  INT  NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_menu_modifiers_group ON menu_modifiers (group_id);

-- Bookable spaces. A "table" is the generic unit: kind distinguishes a physical
-- table from a private room (high-end venues). state carries both service and
-- availability; held_until lets a booked space auto-revert to available.
CREATE TABLE tables (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id    UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    label       TEXT NOT NULL,
    kind        TEXT NOT NULL DEFAULT 'table',      -- table | room
    zone        TEXT NOT NULL DEFAULT '',           -- floor / area grouping
    seats       INT  NOT NULL DEFAULT 0,
    public_code TEXT NOT NULL,                       -- opaque code embedded in the QR
    state       TEXT NOT NULL DEFAULT 'available',   -- available|booked|seated|ordering|bill_requested|out_of_service
    held_until  TIMESTAMPTZ,                         -- when booked, auto-release after this time
    active      BOOLEAN NOT NULL DEFAULT true,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    UNIQUE (venue_id, public_code)
);
CREATE INDEX idx_tables_venue ON tables (venue_id);
CREATE INDEX idx_tables_deleted_at ON tables (deleted_at);
-- Supports the scheduled auto-release of expired holds.
CREATE INDEX idx_tables_hold ON tables (held_until) WHERE held_until IS NOT NULL;
