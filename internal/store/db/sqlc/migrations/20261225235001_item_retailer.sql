-- +goose Up
-- +goose StatementBegin
ALTER TABLE items ADD COLUMN retailer text;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS retailer;
-- +goose StatementEnd
