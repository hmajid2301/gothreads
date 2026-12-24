-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
    ADD COLUMN formality text CHECK (formality IN ('casual', 'smart_casual', 'smart', 'formal')),
    ADD COLUMN formality_reviewed_at timestamptz,
    DROP CONSTRAINT items_outerwear_type_check,
    ADD CONSTRAINT items_outerwear_type_check CHECK (
        outerwear_type IN ('Jumper', 'Cardigan', 'Hoodie', 'Sweatshirt', 'Fleece', 'Gilet', 'Jacket', 'Coat', 'Blazer', 'Suit', 'Raincoat', 'Other')
    );
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE items SET outerwear_type = 'Other' WHERE outerwear_type = 'Suit';

ALTER TABLE items
    DROP CONSTRAINT items_outerwear_type_check,
    ADD CONSTRAINT items_outerwear_type_check CHECK (
        outerwear_type IN ('Jumper', 'Cardigan', 'Hoodie', 'Sweatshirt', 'Fleece', 'Gilet', 'Jacket', 'Coat', 'Blazer', 'Raincoat', 'Other')
    ),
    DROP COLUMN formality_reviewed_at,
    DROP COLUMN formality;
-- +goose StatementEnd
