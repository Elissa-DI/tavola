CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE venues (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT NOT NULL,
    slug       TEXT NOT NULL UNIQUE,
    venue_type TEXT NOT NULL DEFAULT 'restaurant',
    deployment TEXT NOT NULL DEFAULT 'pooled',
    status     TEXT NOT NULL DEFAULT 'active',
    modules    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

CREATE INDEX idx_venues_deleted_at ON venues (deleted_at);
