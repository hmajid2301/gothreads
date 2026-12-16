-- +goose Up
-- +goose StatementBegin
ALTER TABLE share_links ADD COLUMN show_sizes boolean NOT NULL DEFAULT false;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE share_links DROP COLUMN show_sizes;
-- +goose StatementEnd
