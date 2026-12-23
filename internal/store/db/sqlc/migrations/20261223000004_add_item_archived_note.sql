-- +goose Up
ALTER TABLE items ADD COLUMN archived_note text;

-- +goose Down
ALTER TABLE items DROP COLUMN archived_note;
