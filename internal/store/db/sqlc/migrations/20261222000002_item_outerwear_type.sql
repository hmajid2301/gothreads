-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
    ADD COLUMN outerwear_type TEXT CHECK (
        outerwear_type IN ('Jumper', 'Cardigan', 'Hoodie', 'Sweatshirt', 'Fleece', 'Gilet', 'Jacket', 'Coat', 'Blazer', 'Raincoat', 'Other')
    ),
    ADD CONSTRAINT items_outerwear_type_only_on_outerwear CHECK (outerwear_type IS NULL OR category = 'Outerwear');

CREATE OR REPLACE FUNCTION item_search_text(i items) RETURNS text AS $$
    SELECT lower(concat_ws(' ',
        i.name, i.brand, i.color, i.category, i.accessory_type, i.outerwear_type,
        concat_ws(' ', size_label(i.size_system, i.size_value), (SELECT string_agg(size_label(e->>'system', e->>'value'), ' ') FROM jsonb_array_elements(i.size_extra) e)),
        (SELECT string_agg(m->>'name', ' ') FROM jsonb_array_elements(i.materials) m),
        i.description
    ));
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION item_search_document(i items) RETURNS tsvector AS $$
    SELECT
        setweight(to_tsvector('english', coalesce(i.name, '')), 'A')
        || setweight(to_tsvector('english', concat_ws(' ', i.brand, i.color, i.category, i.accessory_type, i.outerwear_type,
            (SELECT string_agg(m->>'name', ' ') FROM jsonb_array_elements(i.materials) m))), 'B')
        || setweight(to_tsvector('english', concat_ws(' ', size_label(i.size_system, i.size_value),
            (SELECT string_agg(size_label(e->>'system', e->>'value'), ' ') FROM jsonb_array_elements(i.size_extra) e))), 'C')
        || setweight(to_tsvector('english', coalesce(i.description, '')), 'D');
$$ LANGUAGE sql IMMUTABLE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION item_search_text(i items) RETURNS text AS $$
    SELECT lower(concat_ws(' ',
        i.name, i.brand, i.color, i.category, i.accessory_type,
        concat_ws(' ', size_label(i.size_system, i.size_value), (SELECT string_agg(size_label(e->>'system', e->>'value'), ' ') FROM jsonb_array_elements(i.size_extra) e)),
        (SELECT string_agg(m->>'name', ' ') FROM jsonb_array_elements(i.materials) m),
        i.description
    ));
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION item_search_document(i items) RETURNS tsvector AS $$
    SELECT
        setweight(to_tsvector('english', coalesce(i.name, '')), 'A')
        || setweight(to_tsvector('english', concat_ws(' ', i.brand, i.color, i.category, i.accessory_type,
            (SELECT string_agg(m->>'name', ' ') FROM jsonb_array_elements(i.materials) m))), 'B')
        || setweight(to_tsvector('english', concat_ws(' ', size_label(i.size_system, i.size_value),
            (SELECT string_agg(size_label(e->>'system', e->>'value'), ' ') FROM jsonb_array_elements(i.size_extra) e))), 'C')
        || setweight(to_tsvector('english', coalesce(i.description, '')), 'D');
$$ LANGUAGE sql IMMUTABLE;

ALTER TABLE items
    DROP CONSTRAINT IF EXISTS items_outerwear_type_only_on_outerwear,
    DROP COLUMN IF EXISTS outerwear_type;
-- +goose StatementEnd
