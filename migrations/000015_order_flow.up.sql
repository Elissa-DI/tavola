-- Order flow: who works each station, guest self-ordering, and the bookkeeping
-- that automatic waiter dispatch needs.

-- Staff assigned to a station. They get its new tickets and may advance them.
-- A station with nobody assigned falls back to the Kitchen/Bar role.
CREATE TABLE IF NOT EXISTS station_staff (
    station_id UUID NOT NULL REFERENCES stations (id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    venue_id   UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (station_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_station_staff_user ON station_staff (user_id);
CREATE INDEX IF NOT EXISTS idx_station_staff_venue ON station_staff (venue_id);

ALTER TABLE orders
    ADD COLUMN IF NOT EXISTS source        TEXT NOT NULL DEFAULT 'staff',     -- staff | guest
    ADD COLUMN IF NOT EXISTS drinks_timing TEXT NOT NULL DEFAULT 'immediate', -- immediate | with_order
    ADD COLUMN IF NOT EXISTS public_token  TEXT,                              -- guest tracking link, unguessable
    ADD COLUMN IF NOT EXISTS client_key    TEXT;                              -- sent by the app so a retry never orders twice
CREATE UNIQUE INDEX IF NOT EXISTS idx_orders_public_token ON orders (public_token) WHERE public_token IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_orders_client_key ON orders (venue_id, client_key) WHERE client_key IS NOT NULL;

ALTER TABLE tickets
    ADD COLUMN IF NOT EXISTS assigned_at         TIMESTAMPTZ,                    -- when the current waiter was assigned
    ADD COLUMN IF NOT EXISTS waiting_notified_at TIMESTAMPTZ,                    -- managers were told no waiter is on shift
    ADD COLUMN IF NOT EXISTS auto_served         BOOLEAN NOT NULL DEFAULT false; -- closed by the scheduler, not by a tap
UPDATE tickets SET assigned_at = COALESCE(ready_at, updated_at)
WHERE assigned_waiter_id IS NOT NULL AND assigned_at IS NULL;
-- The dispatch job reads undelivered tickets across all venues every minute.
CREATE INDEX IF NOT EXISTS idx_tickets_ready ON tickets (ready_at) WHERE status = 'ready';
