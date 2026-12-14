-- +goose Up
-- +goose StatementBegin
ALTER TABLE items ADD COLUMN is_draft BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE outfits ADD COLUMN is_draft BOOLEAN NOT NULL DEFAULT false;

CREATE INDEX items_user_draft_idx ON items (user_id) WHERE is_draft;
CREATE INDEX outfits_user_draft_idx ON outfits (user_id) WHERE is_draft;

ALTER TABLE items ADD CONSTRAINT items_category_unless_draft CHECK (is_draft OR category <> '');
ALTER TABLE outfits ADD CONSTRAINT outfits_name_unless_draft CHECK (is_draft OR name <> '');

DELETE FROM share_links WHERE outfit_id IS NULL;
ALTER TABLE share_links ADD CONSTRAINT share_links_outfit_required CHECK (outfit_id IS NOT NULL);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE share_links DROP CONSTRAINT IF EXISTS share_links_outfit_required;
ALTER TABLE outfits DROP CONSTRAINT IF EXISTS outfits_name_unless_draft;
ALTER TABLE items DROP CONSTRAINT IF EXISTS items_category_unless_draft;
DROP INDEX IF EXISTS outfits_user_draft_idx;
DROP INDEX IF EXISTS items_user_draft_idx;
ALTER TABLE outfits DROP COLUMN IF EXISTS is_draft;
ALTER TABLE items DROP COLUMN IF EXISTS is_draft;
-- +goose StatementEnd
