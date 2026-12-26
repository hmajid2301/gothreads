-- +goose Up
-- +goose StatementBegin
ALTER TABLE outfit_days ADD COLUMN IF NOT EXISTS logged_from_plan BOOLEAN NOT NULL DEFAULT FALSE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outfit_days DROP COLUMN IF EXISTS logged_from_plan;
-- +goose StatementEnd
