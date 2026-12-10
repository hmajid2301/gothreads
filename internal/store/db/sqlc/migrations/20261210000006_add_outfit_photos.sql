-- +goose Up
-- +goose StatementBegin

CREATE TABLE IF NOT EXISTS outfit_photos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    outfit_id UUID NOT NULL REFERENCES outfits (id) ON DELETE CASCADE,
    image_url TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS outfit_photos_outfit_id_idx ON outfit_photos (outfit_id, created_at DESC);

ALTER TABLE outfit_photos ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfit_photos FORCE ROW LEVEL SECURITY;

CREATE POLICY outfit_photos_owner ON outfit_photos USING (user_id = app_current_user_id());

ALTER TABLE outfit_days ADD COLUMN IF NOT EXISTS photo_url TEXT;

GRANT SELECT, INSERT, UPDATE, DELETE ON outfit_photos TO gothreads_app_user;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outfit_days DROP COLUMN IF EXISTS photo_url;
DROP POLICY IF EXISTS outfit_photos_owner ON outfit_photos;
DROP TABLE IF EXISTS outfit_photos;
-- +goose StatementEnd
