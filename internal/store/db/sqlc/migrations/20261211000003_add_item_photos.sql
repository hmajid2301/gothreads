-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS item_photos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    image_url TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS item_photos_item_id_idx ON item_photos (item_id, created_at);

ALTER TABLE item_photos ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_photos FORCE ROW LEVEL SECURITY;

CREATE POLICY item_photos_owner ON item_photos USING (user_id = app_current_user_id());

-- Visible to share viewers whenever the parent item is (items RLS applies inside the subquery).
CREATE POLICY item_photos_shared ON item_photos FOR SELECT
    USING (EXISTS (SELECT 1 FROM items i WHERE i.id = item_photos.item_id));

GRANT SELECT, INSERT, UPDATE, DELETE ON item_photos TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS item_photos_shared ON item_photos;
DROP POLICY IF EXISTS item_photos_owner ON item_photos;
DROP TABLE IF EXISTS item_photos;
-- +goose StatementEnd
