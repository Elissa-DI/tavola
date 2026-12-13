DROP TABLE IF EXISTS waiter_availability;
DROP TABLE IF EXISTS order_items;
DROP TABLE IF EXISTS tickets;
DROP TABLE IF EXISTS orders;

ALTER TABLE menu_items DROP COLUMN IF EXISTS prep_minutes;
