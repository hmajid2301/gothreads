-- +goose Up
-- +goose StatementBegin
ALTER TABLE items ADD COLUMN outdoor_layer BOOLEAN;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS outdoor_layer;
-- +goose StatementEnd
