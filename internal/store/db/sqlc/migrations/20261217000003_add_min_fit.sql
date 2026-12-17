-- +goose Up
ALTER TABLE user_settings
    ADD COLUMN IF NOT EXISTS min_fit SMALLINT NOT NULL DEFAULT 3 CHECK (min_fit BETWEEN 0 AND 5);

-- +goose Down
ALTER TABLE user_settings DROP COLUMN IF EXISTS min_fit;
