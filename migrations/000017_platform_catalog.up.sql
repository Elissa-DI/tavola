-- Admin-managed catalog: venue types, default role templates, platform settings,
-- and the purge date of a deleted venue.

CREATE TABLE IF NOT EXISTS venue_types (
    key        TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    icon       TEXT NOT NULL DEFAULT 'store',
    active     BOOLEAN NOT NULL DEFAULT true,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO venue_types (key, name, icon, sort_order) VALUES
    ('restaurant', 'Restaurant', 'utensils', 10),
    ('bar', 'Bar', 'wine', 20),
    ('cafe', 'Café', 'coffee', 30),
    ('hybrid', 'Hybrid', 'store', 40),
    ('hotel', 'Hotel', 'hotel', 50)
ON CONFLICT (key) DO NOTHING;
-- Any type already on a venue must exist before the foreign key does.
INSERT INTO venue_types (key, name, sort_order)
SELECT DISTINCT venue_type, initcap(replace(venue_type, '_', ' ')), 100 FROM venues
ON CONFLICT (key) DO NOTHING;

ALTER TABLE venues DROP CONSTRAINT IF EXISTS venues_venue_type_fkey;
ALTER TABLE venues ADD CONSTRAINT venues_venue_type_fkey
    FOREIGN KEY (venue_type) REFERENCES venue_types (key);
CREATE INDEX IF NOT EXISTS idx_venues_type ON venues (venue_type);

-- Deleting a venue is a soft delete; purge_after is when its data may be erased.
ALTER TABLE venues ADD COLUMN IF NOT EXISTS purge_after TIMESTAMPTZ;
UPDATE venues SET purge_after = deleted_at + INTERVAL '30 days'
WHERE deleted_at IS NOT NULL AND purge_after IS NULL;

-- Role templates copied into every new venue. Seeded at startup from the code's
-- defaults. known_permissions is the catalog as of the last sync, so permissions
-- added by a later release reach the templates without undoing an admin's edits.
CREATE TABLE IF NOT EXISTS role_templates (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name              TEXT NOT NULL UNIQUE,
    description       TEXT NOT NULL DEFAULT '',
    permissions       TEXT[] NOT NULL DEFAULT '{}',
    known_permissions TEXT[] NOT NULL DEFAULT '{}',
    sort_order        INT NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row per overridden setting; a missing row means "use the environment".
CREATE TABLE IF NOT EXISTS platform_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_by UUID REFERENCES platform_admins (id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
