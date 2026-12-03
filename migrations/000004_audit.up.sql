CREATE TABLE audit_logs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id      UUID,
    actor_user_id UUID,
    action        TEXT NOT NULL,
    path          TEXT NOT NULL DEFAULT '',
    status        INT NOT NULL DEFAULT 0,
    request_id    TEXT NOT NULL DEFAULT '',
    ip            TEXT NOT NULL DEFAULT '',
    metadata      JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_audit_venue ON audit_logs (venue_id);
CREATE INDEX idx_audit_actor ON audit_logs (actor_user_id);
CREATE INDEX idx_audit_created ON audit_logs (created_at);
