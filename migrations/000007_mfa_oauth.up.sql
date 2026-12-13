-- MFA + email verification columns on staff users.
ALTER TABLE users
    ADD COLUMN mfa_enabled       BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN mfa_secret_enc    TEXT NOT NULL DEFAULT '', -- AES-GCM encrypted TOTP secret (base64)
    ADD COLUMN email_verified    BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN email_verified_at TIMESTAMPTZ,
    -- Set-your-password reminder throttle: how many nudges an account with an
    -- unchanged temporary password has received, and when the last one went out.
    ADD COLUMN temp_pw_reminder_count INT NOT NULL DEFAULT 0,
    ADD COLUMN temp_pw_reminder_at    TIMESTAMPTZ;

-- One-time MFA recovery codes (hashed). Consumed when a code is used.
CREATE TABLE mfa_recovery_codes (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash  TEXT NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_mfa_recovery_user ON mfa_recovery_codes (user_id);

-- Linked third-party sign-in identities (Google, Apple, ...). A provider subject
-- maps to exactly one user; a user may link several providers.
CREATE TABLE user_identities (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider   TEXT NOT NULL,          -- 'google' | 'apple'
    subject    TEXT NOT NULL,          -- provider's stable user id (sub claim)
    email      TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, subject)
);
CREATE INDEX idx_user_identities_user ON user_identities (user_id);

-- Single-use, hashed email-verification tokens.
CREATE TABLE email_verification_tokens (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_email_verification_hash ON email_verification_tokens (token_hash);
