-- +goose Up
ALTER TABLE items ADD COLUMN care_instructions jsonb NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(care_instructions) = 'array');

-- +goose Down
ALTER TABLE items DROP COLUMN care_instructions;
