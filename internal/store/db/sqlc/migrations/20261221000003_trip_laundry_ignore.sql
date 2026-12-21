-- +goose Up
ALTER TABLE trip_items ADD COLUMN laundry_ignored boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE trip_items DROP COLUMN IF EXISTS laundry_ignored;
