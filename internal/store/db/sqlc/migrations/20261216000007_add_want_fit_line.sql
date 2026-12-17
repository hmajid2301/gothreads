-- +goose Up
ALTER TABLE wants
    ADD COLUMN fit_line text CHECK (char_length(fit_line) <= 300);

-- +goose Down
ALTER TABLE wants
    DROP COLUMN fit_line;
