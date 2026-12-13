-- Phase 5: orders engine — orders, snapshotted line items, station tickets,
-- and waiter availability for dispatch.

-- Estimated prep time per menu item, used to compute ticket/remote-order ETAs.
ALTER TABLE menu_items ADD COLUMN prep_minutes INT NOT NULL DEFAULT 0;

-- Orders. One order per dine-in table sitting, takeaway, or remote request.
CREATE TABLE orders (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id      UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    table_id      UUID REFERENCES tables (id) ON DELETE SET NULL, -- dine-in only
    type          TEXT NOT NULL DEFAULT 'dine_in',  -- dine_in | takeaway | remote
    status        TEXT NOT NULL DEFAULT 'open',     -- open|in_progress|ready|served|completed|cancelled
    guest_name    TEXT NOT NULL DEFAULT '',
    guest_phone   TEXT NOT NULL DEFAULT '',
    notes         TEXT NOT NULL DEFAULT '',
    subtotal_cents BIGINT NOT NULL DEFAULT 0,
    currency      TEXT NOT NULL DEFAULT 'USD',
    created_by    UUID REFERENCES users (id) ON DELETE SET NULL, -- staff who took it (null for guest-placed)
    eta_at        TIMESTAMPTZ,  -- remote orders: estimated ready time
    placed_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    ready_at      TIMESTAMPTZ,
    served_at     TIMESTAMPTZ,
    completed_at  TIMESTAMPTZ,
    cancelled_at  TIMESTAMPTZ,
    cancel_reason TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
CREATE INDEX idx_orders_venue ON orders (venue_id);
CREATE INDEX idx_orders_status ON orders (venue_id, status);
CREATE INDEX idx_orders_table ON orders (table_id);
CREATE INDEX idx_orders_deleted_at ON orders (deleted_at);

-- Station tickets: an order fans out into one ticket per station.
CREATE TABLE tickets (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id          UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    order_id          UUID NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    station_id        UUID REFERENCES stations (id) ON DELETE SET NULL, -- null = unrouted/counter
    status            TEXT NOT NULL DEFAULT 'queued', -- queued|preparing|ready|served|cancelled
    assigned_waiter_id UUID REFERENCES users (id) ON DELETE SET NULL,
    est_prep_minutes  INT NOT NULL DEFAULT 0,
    queued_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    preparing_at      TIMESTAMPTZ,
    ready_at          TIMESTAMPTZ,
    served_at         TIMESTAMPTZ,
    cancelled_at      TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_tickets_venue_status ON tickets (venue_id, status);
CREATE INDEX idx_tickets_order ON tickets (order_id);
CREATE INDEX idx_tickets_station ON tickets (station_id);
CREATE INDEX idx_tickets_waiter ON tickets (assigned_waiter_id);

-- Order line items. All menu facts are snapshotted at order time so later menu
-- edits never rewrite order history. Modifiers are snapshotted as JSON.
CREATE TABLE order_items (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id        UUID NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    ticket_id       UUID REFERENCES tickets (id) ON DELETE SET NULL,
    venue_id        UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    menu_item_id    UUID,          -- reference only; may be deleted later
    variant_id      UUID,
    station_id      UUID,          -- snapshot of the item's routing at order time
    name_snapshot   TEXT NOT NULL,
    variant_name    TEXT NOT NULL DEFAULT '',
    unit_price_cents BIGINT NOT NULL DEFAULT 0,
    quantity        INT NOT NULL DEFAULT 1,
    line_total_cents BIGINT NOT NULL DEFAULT 0,
    notes           TEXT NOT NULL DEFAULT '',
    modifiers       JSONB NOT NULL DEFAULT '[]'::jsonb, -- [{modifier_id,name,price_cents}]
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_order_items_order ON order_items (order_id);
CREATE INDEX idx_order_items_ticket ON order_items (ticket_id);

-- Waiter availability for dispatch. A staff member toggles themselves on-shift;
-- ready tickets are assigned to the available waiter with the lightest load.
CREATE TABLE waiter_availability (
    venue_id   UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    available  BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (venue_id, user_id)
);
CREATE INDEX idx_waiter_availability_avail ON waiter_availability (venue_id, available);
