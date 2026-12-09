-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
    ADD COLUMN washing_details TEXT CHECK (char_length(washing_details) <= 2000),
    ADD COLUMN acquired_on DATE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items
    DROP COLUMN IF EXISTS acquired_on,
    DROP COLUMN IF EXISTS washing_details;
-- +goose StatementEnd
