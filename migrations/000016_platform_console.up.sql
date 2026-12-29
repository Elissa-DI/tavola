-- Platform console: a full audit trail, account locks set by an admin, invited
-- platform admins, and sessions that must refresh after a permission change.

-- Who did what. "action" becomes a readable name ("Cancel order"); the HTTP
-- method moves to its own column. Bodies, passwords and tokens are never stored.
ALTER TABLE audit_logs
    ADD COLUMN IF NOT EXISTS method         TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS actor_type     TEXT NOT NULL DEFAULT '', -- user | platform | guest | anonymous
    ADD COLUMN IF NOT EXISTS actor_admin_id UUID,
    ADD COLUMN IF NOT EXISTS actor_email    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS target_type    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS target_id      TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS user_agent     TEXT NOT NULL DEFAULT '';

UPDATE audit_logs SET method = action
WHERE method = '' AND action IN ('POST', 'PUT', 'PATCH', 'DELETE');
UPDATE audit_logs a SET actor_type = 'user', actor_email = u.email
FROM users u WHERE a.actor_type = '' AND u.id = a.actor_user_id;
-- Older console entries did not store the admin, only that one got through.
UPDATE audit_logs SET actor_type = 'platform'
WHERE actor_type = '' AND status < 400 AND path LIKE '/api/v1/platform/%' AND path NOT LIKE '/api/v1/platform/auth/%';
UPDATE audit_logs SET actor_type = CASE WHEN actor_user_id IS NULL THEN 'anonymous' ELSE 'user' END
WHERE actor_type = '';

CREATE INDEX IF NOT EXISTS idx_audit_venue_created ON audit_logs (venue_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_actor_created ON audit_logs (actor_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_admin_created ON audit_logs (actor_admin_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_action ON audit_logs (action);

-- A lock set by a platform admin. Unlike locked_until, a password reset or a
-- successful sign-in does not lift it.
ALTER TABLE users ADD COLUMN IF NOT EXISTS admin_locked_until TIMESTAMPTZ;

-- Set to the session's current refresh hash when the user's permissions change:
-- access tokens are refused until the next refresh replaces the hash.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS stale_refresh_hash TEXT;
CREATE INDEX IF NOT EXISTS idx_sessions_venue ON sessions (venue_id);

-- Single-use set-password links for platform admins (only the hash is stored).
CREATE TABLE IF NOT EXISTS platform_admin_tokens (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id   UUID NOT NULL REFERENCES platform_admins (id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_platform_admin_tokens_hash ON platform_admin_tokens (token_hash);
CREATE INDEX IF NOT EXISTS idx_platform_admin_tokens_admin ON platform_admin_tokens (admin_id);
