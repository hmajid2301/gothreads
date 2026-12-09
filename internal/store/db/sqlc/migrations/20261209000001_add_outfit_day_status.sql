-- +goose Up
-- +goose StatementBegin

ALTER TABLE outfit_days
    ADD COLUMN status TEXT NOT NULL DEFAULT 'worn' CHECK (status IN ('planned', 'worn'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outfit_days DROP COLUMN IF EXISTS status;
-- +goose StatementEnd
