-- +goose Up
-- +goose StatementBegin
ALTER TABLE items ADD COLUMN in_wash_since timestamptz;
UPDATE items SET in_wash_since = now() WHERE in_wash;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS in_wash_since;
-- +goose StatementEnd
