-- When guests pay, chosen per venue: before the order is prepared, at the end,
-- or whenever suits them. It applies to new orders only.
ALTER TABLE venues ADD COLUMN IF NOT EXISTS pay_timing TEXT NOT NULL DEFAULT 'first'
    CHECK (pay_timing IN ('first', 'after', 'any'));

-- The choice belongs to the Owner role, who may give it to others.
INSERT INTO permissions (code, description)
VALUES ('venue.payment_timing', 'Decide when guests pay')
ON CONFLICT (code) DO NOTHING;
INSERT INTO role_permissions (role_id, permission_code)
SELECT id, 'venue.payment_timing' FROM roles WHERE is_system AND name = 'Owner'
ON CONFLICT DO NOTHING;
