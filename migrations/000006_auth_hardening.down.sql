DROP TABLE IF EXISTS platform_sessions;
DROP TABLE IF EXISTS platform_admins;
DROP TABLE IF EXISTS password_reset_tokens;

ALTER TABLE users
    DROP COLUMN IF EXISTS invited_by,
    DROP COLUMN IF EXISTS locked_until,
    DROP COLUMN IF EXISTS failed_login_count,
    DROP COLUMN IF EXISTS password_changed_at,
    DROP COLUMN IF EXISTS must_change_password;
