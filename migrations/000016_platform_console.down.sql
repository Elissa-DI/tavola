DROP TABLE IF EXISTS platform_admin_tokens;
DROP INDEX IF EXISTS idx_sessions_venue;
ALTER TABLE sessions DROP COLUMN IF EXISTS stale_refresh_hash;
ALTER TABLE users DROP COLUMN IF EXISTS admin_locked_until;
DROP INDEX IF EXISTS idx_audit_venue_created;
DROP INDEX IF EXISTS idx_audit_actor_created;
DROP INDEX IF EXISTS idx_audit_admin_created;
DROP INDEX IF EXISTS idx_audit_action;
UPDATE audit_logs SET action = method WHERE method <> '';
ALTER TABLE audit_logs
    DROP COLUMN IF EXISTS method,
    DROP COLUMN IF EXISTS actor_type,
    DROP COLUMN IF EXISTS actor_admin_id,
    DROP COLUMN IF EXISTS actor_email,
    DROP COLUMN IF EXISTS target_type,
    DROP COLUMN IF EXISTS target_id,
    DROP COLUMN IF EXISTS user_agent;
