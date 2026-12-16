-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION size_label(system text, value text) RETURNS text AS $$
    SELECT CASE
        WHEN system IS NULL OR value IS NULL THEN NULL
        WHEN system IN ('uk', 'uk_dress', 'uk_tailored') THEN 'UK ' || value
        WHEN system IN ('eu', 'eu_tailored') THEN 'EU ' || value
        WHEN system = 'us' THEN 'US ' || value
        WHEN system = 'cm' THEN value || ' cm'
        WHEN system = 'chest' THEN 'Chest ' || value
        ELSE value
    END;
$$ LANGUAGE sql IMMUTABLE;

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
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION item_search_text(i items) RETURNS text AS $$
    SELECT lower(concat_ws(' ',
        i.name, i.brand, i.color, i.category, i.accessory_type,
        concat_ws(' ', i.size_value, (SELECT string_agg(e->>'value', ' ') FROM jsonb_array_elements(i.size_extra) e)),
        (SELECT string_agg(m->>'name', ' ') FROM jsonb_array_elements(i.materials) m),
        i.description
    ));
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION item_search_document(i items) RETURNS tsvector AS $$
    SELECT
        setweight(to_tsvector('english', coalesce(i.name, '')), 'A')
        || setweight(to_tsvector('english', concat_ws(' ', i.brand, i.color, i.category, i.accessory_type,
            (SELECT string_agg(m->>'name', ' ') FROM jsonb_array_elements(i.materials) m))), 'B')
        || setweight(to_tsvector('english', concat_ws(' ', i.size_value,
            (SELECT string_agg(e->>'value', ' ') FROM jsonb_array_elements(i.size_extra) e))), 'C')
        || setweight(to_tsvector('english', coalesce(i.description, '')), 'D');
$$ LANGUAGE sql IMMUTABLE;

DROP FUNCTION size_label(text, text);
-- +goose StatementEnd
