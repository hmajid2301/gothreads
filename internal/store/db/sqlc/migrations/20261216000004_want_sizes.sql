-- +goose Up
-- +goose StatementBegin
ALTER TABLE wants
    ADD COLUMN brand text CHECK (char_length(brand) <= 100),
    ADD COLUMN category text CHECK (category IN ('Tops', 'Bottoms', 'Shoes', 'Outerwear', 'Accessories', 'Dresses')),
    ADD COLUMN size_system text CHECK (size_system IN ('uk', 'eu', 'us', 'cm', 'letter', 'chest', 'uk_dress', 'uk_tailored', 'eu_tailored', 'waist_leg', 'one_size', 'other')),
    ADD COLUMN size_value text CHECK (char_length(size_value) BETWEEN 1 AND 100),
    ADD CONSTRAINT wants_size_pair CHECK ((size_system IS NULL) = (size_value IS NULL));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE wants
    DROP CONSTRAINT wants_size_pair,
    DROP COLUMN size_value,
    DROP COLUMN size_system,
    DROP COLUMN category,
    DROP COLUMN brand;
-- +goose StatementEnd
