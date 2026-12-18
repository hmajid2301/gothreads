-- +goose Up
ALTER TABLE item_fit_checks ADD COLUMN IF NOT EXISTS saved_level SMALLINT CHECK (saved_level BETWEEN 1 AND 5);

-- +goose Down
ALTER TABLE item_fit_checks DROP COLUMN IF EXISTS saved_level;
