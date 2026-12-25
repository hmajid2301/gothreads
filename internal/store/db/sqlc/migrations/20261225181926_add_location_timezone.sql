-- +goose Up
-- +goose StatementBegin
ALTER TABLE user_settings ADD COLUMN location_timezone TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE user_settings DROP COLUMN IF EXISTS location_timezone;
-- +goose StatementEnd
