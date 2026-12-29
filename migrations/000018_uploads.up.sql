-- Uploaded images. The bytes live in object storage; this table records who owns
-- each object, so a venue can only use its own and unused ones can be removed.
CREATE TABLE IF NOT EXISTS uploads (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    venue_id     UUID NOT NULL REFERENCES venues (id) ON DELETE CASCADE,
    object_key   TEXT NOT NULL UNIQUE,              -- menu/<venue_id>/<uuid>
    content_type TEXT NOT NULL,
    size_bytes   BIGINT NOT NULL,
    uploaded_by  UUID REFERENCES users (id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_uploads_venue ON uploads (venue_id);
CREATE INDEX IF NOT EXISTS idx_uploads_created_at ON uploads (created_at);
-- Finds the dishes that still use an image before it is removed.
CREATE INDEX IF NOT EXISTS idx_menu_items_image ON menu_items (venue_id, image_url) WHERE image_url <> '';
