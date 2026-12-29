DROP INDEX IF EXISTS idx_tickets_ready;
ALTER TABLE tickets
    DROP COLUMN IF EXISTS auto_served,
    DROP COLUMN IF EXISTS waiting_notified_at,
    DROP COLUMN IF EXISTS assigned_at;
DROP INDEX IF EXISTS idx_orders_client_key;
DROP INDEX IF EXISTS idx_orders_public_token;
ALTER TABLE orders
    DROP COLUMN IF EXISTS client_key,
    DROP COLUMN IF EXISTS public_token,
    DROP COLUMN IF EXISTS drinks_timing,
    DROP COLUMN IF EXISTS source;
DROP TABLE IF EXISTS station_staff;
