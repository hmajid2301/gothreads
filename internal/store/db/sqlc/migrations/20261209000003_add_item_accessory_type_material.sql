-- +goose Up
-- +goose StatementBegin

-- accessory_type deepens the existing Accessories category; it is only set on
-- accessories. material is free text (blends like "60% cotton") on any item.
ALTER TABLE items
    ADD COLUMN accessory_type TEXT CHECK (
        accessory_type IN ('Bag', 'Belt', 'Hat', 'Scarf', 'Jewellery', 'Watch', 'Sunglasses', 'Gloves', 'Tie', 'Socks', 'Other')
    ),
    ADD COLUMN material TEXT CHECK (char_length(material) <= 100),
    ADD CONSTRAINT items_accessory_type_only_on_accessories CHECK (accessory_type IS NULL OR category = 'Accessories');

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items
    DROP CONSTRAINT IF EXISTS items_accessory_type_only_on_accessories,
    DROP COLUMN IF EXISTS material,
    DROP COLUMN IF EXISTS accessory_type;
-- +goose StatementEnd
