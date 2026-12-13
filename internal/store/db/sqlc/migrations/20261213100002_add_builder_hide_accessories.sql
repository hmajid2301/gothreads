-- +goose Up
-- +goose StatementBegin
ALTER TABLE user_settings ADD COLUMN builder_hide_accessories BOOLEAN NOT NULL DEFAULT TRUE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE user_settings DROP COLUMN IF EXISTS builder_hide_accessories;
-- +goose StatementEnd
