-- Phase 6: invoices & payments — a bill per order with snapshotted line items,
-- tax/tip/discount, and payments collected through a pluggable provider.

-- Per-venue invoice numbering. Incremented inside the same transaction that
-- creates an invoice so numbers are gap-free and human-friendly (INV-000001).
CREATE TABLE invoice_counters (
    venue_id   UUID PRIMARY KEY REFERENCES venues (id) ON DELETE CASCADE,
    next_value BIGINT NOT NULL DEFAULT 1
);

-- Invoices. One active (non-void) invoice per order.
CREATE TABLE invoices (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id          UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    order_id          UUID REFERENCES orders (id) ON DELETE SET NULL,
    number            TEXT NOT NULL,
    status            TEXT NOT NULL DEFAULT 'open', -- draft|open|paid|void|refunded
    currency          TEXT NOT NULL DEFAULT 'USD',
    subtotal_cents    BIGINT NOT NULL DEFAULT 0,
    tax_cents         BIGINT NOT NULL DEFAULT 0,
    tip_cents         BIGINT NOT NULL DEFAULT 0,
    discount_cents    BIGINT NOT NULL DEFAULT 0,
    total_cents       BIGINT NOT NULL DEFAULT 0,
    amount_paid_cents BIGINT NOT NULL DEFAULT 0,
    guest_name        TEXT NOT NULL DEFAULT '',
    guest_email       TEXT NOT NULL DEFAULT '',
    guest_phone       TEXT NOT NULL DEFAULT '',
    notes             TEXT NOT NULL DEFAULT '',
    issued_by         UUID REFERENCES users (id) ON DELETE SET NULL,
    issued_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    paid_at           TIMESTAMPTZ,
    voided_at         TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at        TIMESTAMPTZ
);
CREATE INDEX idx_invoices_venue ON invoices (venue_id);
CREATE INDEX idx_invoices_status ON invoices (venue_id, status);
CREATE INDEX idx_invoices_order ON invoices (order_id);
CREATE INDEX idx_invoices_deleted_at ON invoices (deleted_at);
CREATE UNIQUE INDEX idx_invoices_venue_number ON invoices (venue_id, number);
-- At most one active (not void) invoice per order.
CREATE UNIQUE INDEX idx_invoices_one_active_per_order
    ON invoices (order_id) WHERE order_id IS NOT NULL AND status <> 'void';

-- Invoice line items, snapshotted from the order at issue time.
CREATE TABLE invoice_items (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id       UUID NOT NULL REFERENCES invoices (id) ON DELETE CASCADE,
    venue_id         UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    description      TEXT NOT NULL,
    quantity         INT NOT NULL DEFAULT 1,
    unit_price_cents BIGINT NOT NULL DEFAULT 0,
    line_total_cents BIGINT NOT NULL DEFAULT 0,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_invoice_items_invoice ON invoice_items (invoice_id);

-- Payments against an invoice. Collected through a payment provider (manual for
-- cash/terminal, or an external gateway later). Idempotency key makes retries
-- safe: a repeat with the same key returns the existing payment, never a double
-- charge. A refund is recorded as a row with a negative amount and status refunded.
CREATE TABLE payments (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id        UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    invoice_id      UUID NOT NULL REFERENCES invoices (id) ON DELETE CASCADE,
    provider        TEXT NOT NULL DEFAULT 'manual',
    method          TEXT NOT NULL DEFAULT 'cash', -- cash|card|mobile_money|bank_transfer|other
    amount_cents    BIGINT NOT NULL DEFAULT 0,    -- negative for refunds
    currency        TEXT NOT NULL DEFAULT 'USD',
    status          TEXT NOT NULL DEFAULT 'pending', -- pending|succeeded|failed|refunded
    provider_ref    TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL,
    error           TEXT NOT NULL DEFAULT '',
    created_by      UUID REFERENCES users (id) ON DELETE SET NULL,
    metadata        JSONB NOT NULL DEFAULT '{}'::jsonb,
    captured_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_payments_invoice ON payments (invoice_id);
CREATE INDEX idx_payments_venue ON payments (venue_id);
CREATE UNIQUE INDEX idx_payments_venue_idem ON payments (venue_id, idempotency_key);
