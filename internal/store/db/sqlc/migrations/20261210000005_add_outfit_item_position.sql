-- +goose Up
-- +goose StatementBegin

ALTER TABLE outfit_items ADD COLUMN position INTEGER NOT NULL DEFAULT 0;

UPDATE outfit_items oi
SET position = CASE
    WHEN i.category = 'Accessories' AND i.accessory_type = 'Hat' THEN 0
    WHEN i.category = 'Outerwear' THEN 1
    WHEN i.category IN ('Dresses', 'Tops') THEN 2
    WHEN i.category = 'Bottoms' THEN 3
    WHEN i.category = 'Accessories' AND i.accessory_type = 'Socks' THEN 4
    WHEN i.category = 'Shoes' THEN 5
    ELSE 6
END
FROM items i
WHERE i.id = oi.item_id;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outfit_items DROP COLUMN position;
-- +goose StatementEnd
