-- +goose Up
-- +goose StatementBegin
ALTER TABLE wants
    ADD COLUMN swatch TEXT NOT NULL DEFAULT '',
    ADD COLUMN formality TEXT NOT NULL DEFAULT '';

ALTER TABLE wants
    ADD CONSTRAINT wants_swatch_check CHECK (
        swatch = '' OR swatch IN ('Beige', 'Black', 'Blue', 'Brown', 'Burgundy', 'Green', 'Grey', 'Light blue', 'Navy',
            'Orange', 'Pattern', 'Pink', 'Purple', 'Red', 'Stripes', 'White', 'Yellow')
    ),
    ADD CONSTRAINT wants_formality_check CHECK (
        formality = '' OR formality IN ('casual', 'smart_casual', 'smart', 'formal')
    );
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE wants
    DROP CONSTRAINT IF EXISTS wants_formality_check,
    DROP CONSTRAINT IF EXISTS wants_swatch_check,
    DROP COLUMN IF EXISTS formality,
    DROP COLUMN IF EXISTS swatch;
-- +goose StatementEnd
