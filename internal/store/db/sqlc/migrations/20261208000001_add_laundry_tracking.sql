-- +goose Up
-- +goose StatementBegin

-- One laundry threshold per user for now; per-item or per-category overrides come later.
ALTER TABLE users ADD COLUMN IF NOT EXISTS laundry_threshold INTEGER NOT NULL DEFAULT 5
    CHECK (laundry_threshold > 0);

-- Wears since the item was last washed. wear_count stays the lifetime total (cost per wear).
ALTER TABLE items ADD COLUMN IF NOT EXISTS wears_since_wash INTEGER NOT NULL DEFAULT 0;

-- Existing wears happened before tracking started, so treat them as unwashed.
UPDATE items SET wears_since_wash = wear_count;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS wears_since_wash;
ALTER TABLE users DROP COLUMN IF EXISTS laundry_threshold;
-- +goose StatementEnd
