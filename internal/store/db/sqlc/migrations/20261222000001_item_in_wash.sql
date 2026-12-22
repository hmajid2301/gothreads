-- +goose Up
ALTER TABLE items ADD COLUMN in_wash boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE items DROP COLUMN in_wash;
