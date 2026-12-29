DROP TABLE IF EXISTS shift_attendance;
DROP TABLE IF EXISTS shift_exceptions;
DROP TABLE IF EXISTS shift_assignments;
DROP TABLE IF EXISTS shift_templates;
DELETE FROM package_features WHERE feature = 'shifts';
DELETE FROM permissions WHERE code IN ('shifts.view', 'shifts.manage');
UPDATE venues SET modules = modules - 'shifts' WHERE modules ? 'shifts';
ALTER TABLE venues DROP COLUMN IF EXISTS timezone;
