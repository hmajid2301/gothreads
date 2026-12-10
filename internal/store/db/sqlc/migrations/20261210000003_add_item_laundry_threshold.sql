-- +goose Up
-- +goose StatementBegin
ALTER TABLE items ADD COLUMN IF NOT EXISTS laundry_threshold INTEGER CHECK (laundry_threshold > 0);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS laundry_threshold;
-- +goose StatementEnd
