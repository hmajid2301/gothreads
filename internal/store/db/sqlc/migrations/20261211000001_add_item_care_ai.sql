-- +goose Up
-- +goose StatementBegin
ALTER TABLE items ADD COLUMN IF NOT EXISTS care_ai TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS care_ai;
-- +goose StatementEnd
