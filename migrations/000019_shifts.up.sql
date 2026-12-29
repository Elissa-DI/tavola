-- Shift management: reusable shift templates, who works them (weekly patterns or
-- single days), per-day exceptions, and the attendance record written when a
-- shift starts and ends.

-- Shift times are wall-clock times, so the venue needs a timezone.
ALTER TABLE venues ADD COLUMN IF NOT EXISTS timezone TEXT NOT NULL DEFAULT 'Africa/Kigali';

CREATE TABLE IF NOT EXISTS shift_templates (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id         UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    start_minute     INT NOT NULL CHECK (start_minute BETWEEN 0 AND 1439), -- minutes after local midnight
    end_minute       INT NOT NULL CHECK (end_minute BETWEEN 0 AND 1439),   -- at or before start = ends the next day
    color            TEXT NOT NULL DEFAULT 'emerald',
    days             INT[] NOT NULL DEFAULT '{}',        -- ISO weekdays the shift runs on, 1 = Monday
    break_minutes    INT NOT NULL DEFAULT 0,
    min_staff        INT NOT NULL DEFAULT 1,             -- people needed; fewer is a coverage gap
    takes_orders     BOOLEAN NOT NULL DEFAULT true,      -- people on it receive orders and calls
    times_changed_at TIMESTAMPTZ NOT NULL DEFAULT now(), -- when the hours were last edited
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at       TIMESTAMPTZ,
    CHECK (start_minute <> end_minute)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_shift_templates_name
    ON shift_templates (venue_id, lower(name)) WHERE deleted_at IS NULL;

-- One person on one template: every listed weekday between start_date and
-- end_date (open-ended when NULL). A single day is start_date = end_date.
CREATE TABLE IF NOT EXISTS shift_assignments (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id    UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    user_id     UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    template_id UUID NOT NULL REFERENCES shift_templates (id) ON DELETE CASCADE,
    days        INT[] NOT NULL,
    start_date  DATE NOT NULL,
    end_date    DATE,
    created_by  UUID REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ,
    CHECK (end_date IS NULL OR end_date >= start_date)
);
CREATE INDEX IF NOT EXISTS idx_shift_assignments_venue ON shift_assignments (venue_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_shift_assignments_user ON shift_assignments (user_id) WHERE deleted_at IS NULL;

-- A change to one day of one assignment: a day off, or somebody else works it.
CREATE TABLE IF NOT EXISTS shift_exceptions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id            UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    assignment_id       UUID NOT NULL REFERENCES shift_assignments (id) ON DELETE CASCADE,
    date                DATE NOT NULL,
    kind                TEXT NOT NULL CHECK (kind IN ('off', 'swap')),
    replacement_user_id UUID REFERENCES users (id) ON DELETE CASCADE,
    note                TEXT NOT NULL DEFAULT '',
    created_by          UUID REFERENCES users (id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (assignment_id, date),
    CHECK ((kind = 'swap') = (replacement_user_id IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS idx_shift_exceptions_venue_date ON shift_exceptions (venue_id, date);

-- Written at a shift's start and closed at its end. The scheduled times and the
-- name are snapshots, so history survives later edits. One row per person per
-- worked shift: this uniqueness is what makes the activation job idempotent.
CREATE TABLE IF NOT EXISTS shift_attendance (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id        UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    user_id         UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    assignment_id   UUID NOT NULL REFERENCES shift_assignments (id) ON DELETE CASCADE,
    template_id     UUID NOT NULL REFERENCES shift_templates (id) ON DELETE CASCADE,
    shift_name      TEXT NOT NULL,
    date            DATE NOT NULL,
    scheduled_start TIMESTAMPTZ NOT NULL,
    scheduled_end   TIMESTAMPTZ NOT NULL,
    break_minutes   INT NOT NULL DEFAULT 0,
    clocked_in_at   TIMESTAMPTZ NOT NULL,
    clocked_out_at  TIMESTAMPTZ,
    close_reason    TEXT NOT NULL DEFAULT '', -- '' while open | ended | left_early | removed
    UNIQUE (assignment_id, date, user_id)
);
CREATE INDEX IF NOT EXISTS idx_shift_attendance_venue_date ON shift_attendance (venue_id, date);
CREATE INDEX IF NOT EXISTS idx_shift_attendance_open ON shift_attendance (venue_id) WHERE clocked_out_at IS NULL;

-- Permissions, granted to the existing system roles that manage people.
INSERT INTO permissions (code, description) VALUES
    ('shifts.view', 'View the shift roster and who worked'),
    ('shifts.manage', 'Create shifts and assign staff to them')
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, p.code
FROM roles r CROSS JOIN (VALUES ('shifts.view'), ('shifts.manage')) AS p (code)
WHERE r.is_system AND r.name IN ('Owner', 'Manager')
ON CONFLICT DO NOTHING;

-- Packages at Pro level or above that already include staff management gain it.
INSERT INTO package_features (package_id, feature)
SELECT p.id, 'shifts'
FROM packages p
JOIN package_features f ON f.package_id = p.id AND f.feature = 'staff'
WHERE p.deleted_at IS NULL
  AND p.tier_rank >= COALESCE(
      (SELECT tier_rank FROM packages WHERE lower(key) = 'pro' AND deleted_at IS NULL), 2)
ON CONFLICT DO NOTHING;
