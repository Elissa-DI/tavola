DELETE FROM role_permissions WHERE permission_code = 'venue.payment_timing';
DELETE FROM permissions WHERE code = 'venue.payment_timing';
ALTER TABLE venues DROP COLUMN IF EXISTS pay_timing;
