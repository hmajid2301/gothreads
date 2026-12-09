-- +goose Up
-- +goose StatementBegin

ALTER TABLE users ADD COLUMN IF NOT EXISTS laundry_threshold INTEGER NOT NULL DEFAULT 5
    CHECK (laundry_threshold > 0);

ALTER TABLE items ADD COLUMN IF NOT EXISTS wears_since_wash INTEGER NOT NULL DEFAULT 0;

UPDATE items SET wears_since_wash = wear_count;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS wears_since_wash;
ALTER TABLE users DROP COLUMN IF EXISTS laundry_threshold;
-- +goose StatementEnd
