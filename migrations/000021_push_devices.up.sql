-- Phones that receive push notifications (see docs/PUSH.md).

-- A staff member's phone belongs to the session it signed in with, so everything
-- that ends a session also ends its push. One session is one phone, and a phone
-- belongs to whoever signed in on it last.
CREATE TABLE IF NOT EXISTS staff_push_devices (
    token        TEXT PRIMARY KEY,
    session_id   UUID NOT NULL UNIQUE REFERENCES sessions (id) ON DELETE CASCADE,
    user_id      UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    venue_id     UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    platform     TEXT NOT NULL CHECK (platform IN ('ios', 'android')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_staff_push_devices_user ON staff_push_devices (user_id);

-- A guest has no account: their phone follows one order.
CREATE TABLE IF NOT EXISTS guest_push_devices (
    token        TEXT PRIMARY KEY,
    order_id     UUID NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    platform     TEXT NOT NULL CHECK (platform IN ('ios', 'android')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_guest_push_devices_order ON guest_push_devices (order_id);

-- When the guest was told this ticket is on its way. A ticket can be handed to
-- another waiter, and that is not news to the guest.
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS guest_told_out_at TIMESTAMPTZ;
