-- +goose Up
-- +goose StatementBegin
ALTER TABLE user_settings ADD COLUMN home_sentence_open BOOLEAN NOT NULL DEFAULT TRUE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE user_settings DROP COLUMN IF EXISTS home_sentence_open;
-- +goose StatementEnd
