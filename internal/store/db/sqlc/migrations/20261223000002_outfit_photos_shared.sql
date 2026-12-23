-- +goose Up
-- +goose StatementBegin
-- Visible to share viewers whenever the parent outfit is (outfits RLS applies inside the subquery).
CREATE POLICY outfit_photos_shared ON outfit_photos FOR SELECT
    USING (EXISTS (SELECT 1 FROM outfits o WHERE o.id = outfit_photos.outfit_id));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS outfit_photos_shared ON outfit_photos;
-- +goose StatementEnd
