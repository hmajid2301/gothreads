-- +goose Up
-- +goose StatementBegin

ALTER TABLE items ADD COLUMN archived_at TIMESTAMPTZ;

DROP POLICY IF EXISTS items_shared ON items;
CREATE POLICY items_shared ON items FOR SELECT
    USING (user_id = (SELECT app_share_owner_id()) AND archived_at IS NULL);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS items_shared ON items;
CREATE POLICY items_shared ON items FOR SELECT USING (user_id = (SELECT app_share_owner_id()));
ALTER TABLE items DROP COLUMN IF EXISTS archived_at;
-- +goose StatementEnd
