DROP TABLE IF EXISTS platform_settings;
DROP TABLE IF EXISTS role_templates;
ALTER TABLE venues DROP COLUMN IF EXISTS purge_after;
DROP INDEX IF EXISTS idx_venues_type;
ALTER TABLE venues DROP CONSTRAINT IF EXISTS venues_venue_type_fkey;
DROP TABLE IF EXISTS venue_types;
