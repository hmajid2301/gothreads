-- +goose Up
-- +goose StatementBegin
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- The new search document spans more columns (colour, category, materials…), so the old
-- expression index no longer matches; searches are per-user and RLS-scoped anyway.
DROP INDEX IF EXISTS items_search_idx;

CREATE OR REPLACE FUNCTION item_search_text(i items) RETURNS text AS $$
    SELECT lower(concat_ws(' ',
        i.name, i.brand, i.color, i.category, i.accessory_type, i.size,
        (SELECT string_agg(m->>'name', ' ') FROM jsonb_array_elements(i.materials) m),
        i.description
    ));
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION item_search_document(i items) RETURNS tsvector AS $$
    SELECT
        setweight(to_tsvector('english', coalesce(i.name, '')), 'A')
        || setweight(to_tsvector('english', concat_ws(' ', i.brand, i.color, i.category, i.accessory_type,
            (SELECT string_agg(m->>'name', ' ') FROM jsonb_array_elements(i.materials) m))), 'B')
        || setweight(to_tsvector('english', coalesce(i.size, '')), 'C')
        || setweight(to_tsvector('english', coalesce(i.description, '')), 'D');
$$ LANGUAGE sql IMMUTABLE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS item_search_document(items);
DROP FUNCTION IF EXISTS item_search_text(items);
CREATE INDEX IF NOT EXISTS items_search_idx ON items USING GIN ((
    setweight(to_tsvector('english', name), 'A')
    || setweight(to_tsvector('english', coalesce(brand, '')), 'B')
    || setweight(to_tsvector('english', coalesce(description, '')), 'C')
));
-- +goose StatementEnd
