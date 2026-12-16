-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
    ADD COLUMN size_system text CHECK (size_system IN ('uk', 'eu', 'us', 'cm', 'letter', 'chest', 'uk_dress', 'uk_tailored', 'eu_tailored', 'waist_leg', 'one_size', 'other')),
    ADD COLUMN size_value text CHECK (char_length(size_value) BETWEEN 1 AND 100),
    ADD COLUMN size_extra jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(size_extra) = 'array' AND jsonb_array_length(size_extra) <= 3),
    ADD COLUMN size_fit text CHECK (size_fit IN ('small', 'true', 'large')),
    ADD COLUMN size_fit_note text CHECK (char_length(size_fit_note) <= 100),
    ADD CONSTRAINT items_size_pair CHECK ((size_system IS NULL) = (size_value IS NULL));

UPDATE items i
SET (size_system, size_value) = (
    SELECT COALESCE(p.system, 'other'), COALESCE(p.value, left(x.s, 100))
    FROM (SELECT btrim(i.size) AS s, upper(btrim(i.size)) AS u) x
    LEFT JOIN LATERAL (
        SELECT c.system, c.value FROM (
            SELECT 'uk' AS system, trim_scale(r.m[1]::numeric)::text AS value
            FROM (SELECT regexp_match(x.u, '^UK ?(\d{1,3}(?:\.[05])?)$') AS m) r
            WHERE i.category = 'Shoes' AND r.m[1]::numeric BETWEEN 1 AND 16
            UNION ALL
            SELECT 'eu', trim_scale(r.m[1]::numeric)::text
            FROM (SELECT regexp_match(x.u, '^EU ?(\d{1,3}(?:\.[05])?)$') AS m) r
            WHERE i.category = 'Shoes' AND r.m[1]::numeric BETWEEN 33 AND 50
            UNION ALL
            SELECT 'us', trim_scale(r.m[1]::numeric)::text
            FROM (SELECT regexp_match(x.u, '^US ?(\d{1,3}(?:\.[05])?)$') AS m) r
            WHERE i.category = 'Shoes' AND r.m[1]::numeric BETWEEN 1 AND 17
            UNION ALL
            SELECT 'cm', trim_scale(r.m[1]::numeric)::text
            FROM (SELECT regexp_match(x.u, '^(\d{1,3}(?:\.[05])?) ?CM$') AS m) r
            WHERE i.category = 'Shoes' AND r.m[1]::numeric BETWEEN 20 AND 33
            UNION ALL
            SELECT 'letter', x.u
            WHERE i.category IN ('Tops', 'Outerwear', 'Bottoms', 'Dresses')
              AND x.u = ANY (ARRAY['XXS', 'XS', 'S', 'M', 'L', 'XL', 'XXL', 'XXXL'])
            UNION ALL
            SELECT 'uk_dress', (r.m[1]::int)::text
            FROM (SELECT regexp_match(x.u, '^UK ?(\d{1,3})$') AS m) r
            WHERE i.category IN ('Tops', 'Bottoms', 'Dresses')
              AND r.m[1]::int BETWEEN 4 AND 24 AND r.m[1]::int % 2 = 0
            UNION ALL
            SELECT 'eu', (r.m[1]::int)::text
            FROM (SELECT regexp_match(x.u, '^EU ?(\d{1,3})$') AS m) r
            WHERE i.category IN ('Tops', 'Dresses')
              AND r.m[1]::int BETWEEN 30 AND 52 AND r.m[1]::int % 2 = 0
            UNION ALL
            SELECT 'us', (r.m[1]::int)::text
            FROM (SELECT regexp_match(x.u, '^US ?(\d{1,3})$') AS m) r
            WHERE i.category = 'Dresses'
              AND r.m[1]::int BETWEEN 0 AND 20 AND r.m[1]::int % 2 = 0
            UNION ALL
            SELECT 'chest', (r.m[1]::int)::text
            FROM (SELECT regexp_match(x.u, '^CHEST ?(\d{1,3})$') AS m) r
            WHERE i.category = 'Tops' AND r.m[1]::int BETWEEN 32 AND 50
            UNION ALL
            SELECT 'waist_leg', format('%s/%s', r.m[1]::int, r.m[2]::int)
            FROM (SELECT regexp_match(x.u, '^W?(\d{1,3})\s*[/XL\s]\s*L?(\d{1,3})$') AS m) r
            WHERE i.category = 'Bottoms'
              AND r.m[1]::int BETWEEN 24 AND 48 AND r.m[2]::int BETWEEN 26 AND 38
            UNION ALL
            SELECT 'uk_tailored', format('%s%s', r.m[1]::int, r.m[2])
            FROM (SELECT regexp_match(x.u, '^(?:UK ?)?(\d{1,3}) ?([SRL])$') AS m) r
            WHERE i.category = 'Outerwear' AND r.m[1]::int BETWEEN 34 AND 50
            UNION ALL
            SELECT 'one_size', 'One size'
            WHERE i.category = 'Accessories' AND x.u IN ('ONE SIZE', 'ONESIZE', 'ONE-SIZE', 'OS')
        ) c
        LIMIT 1
    ) p ON true
)
WHERE btrim(coalesce(i.size, '')) <> '';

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

ALTER TABLE items DROP COLUMN size;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items ADD COLUMN size text;

UPDATE items
SET size = CASE size_system
    WHEN 'uk' THEN 'UK ' || size_value
    WHEN 'eu' THEN 'EU ' || size_value
    WHEN 'us' THEN 'US ' || size_value
    WHEN 'uk_dress' THEN 'UK ' || size_value
    WHEN 'uk_tailored' THEN 'UK ' || size_value
    WHEN 'eu_tailored' THEN 'EU ' || size_value
    WHEN 'cm' THEN size_value || ' cm'
    WHEN 'chest' THEN 'Chest ' || size_value
    ELSE size_value
END
WHERE size_system IS NOT NULL;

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

ALTER TABLE items
    DROP CONSTRAINT items_size_pair,
    DROP COLUMN size_system,
    DROP COLUMN size_value,
    DROP COLUMN size_extra,
    DROP COLUMN size_fit,
    DROP COLUMN size_fit_note;
-- +goose StatementEnd
