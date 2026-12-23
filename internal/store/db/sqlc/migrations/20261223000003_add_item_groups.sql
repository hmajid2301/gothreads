-- +goose Up
ALTER TABLE items ADD COLUMN group_id UUID;
CREATE INDEX items_group_id_idx ON items (group_id) WHERE group_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS items_group_id_idx;
ALTER TABLE items DROP COLUMN IF EXISTS group_id;
