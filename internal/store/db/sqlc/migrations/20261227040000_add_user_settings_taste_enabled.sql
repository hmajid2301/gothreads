-- +goose Up
-- +goose StatementBegin
ALTER TABLE user_settings ADD COLUMN taste_enabled BOOLEAN NOT NULL DEFAULT TRUE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE user_settings DROP COLUMN IF EXISTS taste_enabled;
-- +goose StatementEnd
