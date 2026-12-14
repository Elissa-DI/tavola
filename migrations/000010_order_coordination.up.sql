-- Phase 5.1: serve coordination for multi-station orders, and call-a-waiter.

-- A ticket can be served immediately when ready, or held to go out together with
-- the rest of the order (e.g. drinks waiting for the food).
ALTER TABLE tickets
    ADD COLUMN serve_timing TEXT NOT NULL DEFAULT 'immediate'; -- immediate | with_order

-- Guest-initiated requests for a waiter, raised by scanning a table's QR. The
-- distribution engine assigns the alert to an available waiter (or leaves it
-- unassigned for anyone to pick up). table_label is snapshotted for display.
CREATE TABLE waiter_calls (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id        UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    table_id        UUID REFERENCES tables (id) ON DELETE SET NULL,
    table_label     TEXT NOT NULL DEFAULT '',
    waiter_id       UUID REFERENCES users (id) ON DELETE SET NULL, -- alerted waiter (null = nobody free)
    note            TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'pending', -- pending | acknowledged | resolved
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    acknowledged_at TIMESTAMPTZ,
    resolved_at     TIMESTAMPTZ
);
CREATE INDEX idx_waiter_calls_venue_status ON waiter_calls (venue_id, status);
CREATE INDEX idx_waiter_calls_waiter ON waiter_calls (waiter_id, status);
