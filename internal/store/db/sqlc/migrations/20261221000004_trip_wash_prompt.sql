-- +goose Up
ALTER TABLE trips ADD COLUMN wash_prompt_dismissed boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE trips DROP COLUMN IF EXISTS wash_prompt_dismissed;
