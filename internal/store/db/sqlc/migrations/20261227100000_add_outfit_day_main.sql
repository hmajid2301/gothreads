-- +goose Up
ALTER TABLE outfit_days ADD COLUMN is_main BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX outfit_days_one_main_idx ON outfit_days (user_id, worn_on) WHERE is_main;

-- +goose Down
DROP INDEX IF EXISTS outfit_days_one_main_idx;
ALTER TABLE outfit_days DROP COLUMN IF EXISTS is_main;
