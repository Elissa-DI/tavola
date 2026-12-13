DROP TABLE IF EXISTS email_verification_tokens;
DROP TABLE IF EXISTS user_identities;
DROP TABLE IF EXISTS mfa_recovery_codes;

ALTER TABLE users
    DROP COLUMN IF EXISTS temp_pw_reminder_at,
    DROP COLUMN IF EXISTS temp_pw_reminder_count,
    DROP COLUMN IF EXISTS email_verified_at,
    DROP COLUMN IF EXISTS email_verified,
    DROP COLUMN IF EXISTS mfa_secret_enc,
    DROP COLUMN IF EXISTS mfa_enabled;
