-- An order can be paid before it is prepared. Until released_at is set, no
-- station sees such an order. For every other order released_at stays NULL.
ALTER TABLE orders ADD COLUMN IF NOT EXISTS pay_first BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS released_at TIMESTAMPTZ;
