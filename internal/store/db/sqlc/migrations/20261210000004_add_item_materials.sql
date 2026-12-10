-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
    ADD COLUMN materials JSONB NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(materials) = 'array' AND jsonb_array_length(materials) <= 10);

UPDATE items
SET materials = (
    SELECT coalesce(jsonb_agg(
        CASE
            WHEN m.pct BETWEEN 1 AND 100 THEN jsonb_build_object('name', m.name, 'percent', m.pct)
            ELSE jsonb_build_object('name', m.name)
        END ORDER BY m.ord
    ), '[]'::jsonb)
    FROM (
        SELECT DISTINCT ON (lower(name)) ord, name, pct
        FROM (
            SELECT
                p.ord,
                left(upper(left(coalesce(r[2], btrim(p.part)), 1)) || substr(coalesce(r[2], btrim(p.part)), 2), 50) AS name,
                r[1]::int AS pct
            FROM regexp_split_to_table(material, '\s*[,;]\s*') WITH ORDINALITY AS p(part, ord)
            LEFT JOIN LATERAL regexp_match(btrim(p.part), '^(\d{1,3})\s*%\s*(.+)$') AS r ON true
            WHERE btrim(p.part) <> ''
        ) parsed
        ORDER BY lower(name), ord
    ) m
    WHERE m.ord <= 10
)
WHERE material IS NOT NULL AND btrim(material) <> '';

UPDATE items
SET materials = (SELECT jsonb_agg(m - 'percent' ORDER BY ord) FROM jsonb_array_elements(materials) WITH ORDINALITY AS t(m, ord))
WHERE (SELECT sum((m->>'percent')::int) FROM jsonb_array_elements(materials) AS t(m)) > 100;

ALTER TABLE items DROP COLUMN material;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items ADD COLUMN material TEXT CHECK (char_length(material) <= 100);

UPDATE items
SET material = left((
    SELECT string_agg(
        CASE WHEN m ? 'percent' THEN format('%s%% %s', m->>'percent', m->>'name') ELSE m->>'name' END,
        ', ' ORDER BY ord
    )
    FROM jsonb_array_elements(materials) WITH ORDINALITY AS t(m, ord)
), 100)
WHERE jsonb_array_length(materials) > 0;

ALTER TABLE items DROP COLUMN materials;
-- +goose StatementEnd
