-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
    ADD COLUMN pattern text CHECK (
        pattern IN ('none','stripes','pinstripe','check','gingham','houndstooth','herringbone',
                    'polka_dot','floral','camo','leopard','paisley','knit','other')
    );

-- Keep in step with internal/service/patterns/patterns.go. Specific patterns win over
-- 'other' regardless of position, then the nearest match start wins. Colour text is
-- scored before the name.
WITH rules (pattern, words) AS (
    VALUES
        ('pinstripe', 'pinstripe[sd]?'),
        ('stripes', 'stripe[sd]?|breton'),
        ('houndstooth', 'houndstooth|dogtooth'),
        ('herringbone', 'herringbone'),
        ('gingham', 'gingham'),
        ('check', 'check(ed)?|plaid|tartan'),
        ('polka_dot', 'polka[ -]?dot|dot(s|ted)?'),
        ('floral', 'floral'),
        ('camo', 'camo(uflage)?'),
        ('leopard', 'leopard'),
        ('paisley', 'paisley'),
        ('knit', 'cable[ -]?knit|ribbed?|chunky[ -]?knit'),
        ('other', 'pattern(ed)?|print(ed)?|multi[ -]?colou?r(ed)?|tie[ -]?dye|argyle')
),
color_hit AS (
    SELECT i.id, r.pattern, m.pos
    FROM items i
    CROSS JOIN rules r
    CROSS JOIN LATERAL (SELECT regexp_instr(i.color, '\y(?:' || r.words || ')\y', 1, 1, 0, 'i') AS pos) m
    WHERE i.color IS NOT NULL AND m.pos > 0
),
color_best AS (
    SELECT DISTINCT ON (id) id, pattern
    FROM color_hit
    ORDER BY id, (pattern = 'other')::int, pos
),
name_hit AS (
    SELECT i.id, r.pattern, m.pos
    FROM items i
    CROSS JOIN rules r
    CROSS JOIN LATERAL (SELECT regexp_instr(i.name, '\y(?:' || r.words || ')\y', 1, 1, 0, 'i') AS pos) m
    WHERE i.name IS NOT NULL AND m.pos > 0
),
name_best AS (
    SELECT DISTINCT ON (id) id, pattern
    FROM name_hit
    ORDER BY id, (pattern = 'other')::int, pos
),
best AS (
    SELECT COALESCE(cb.id, nb.id) AS id, COALESCE(cb.pattern, nb.pattern) AS pattern
    FROM color_best cb
    FULL JOIN name_best nb ON cb.id = nb.id
)
UPDATE items i SET pattern = best.pattern FROM best WHERE i.id = best.id;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS pattern;
-- +goose StatementEnd
