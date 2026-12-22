-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
    ADD COLUMN color_swatch TEXT CHECK (
        color_swatch IN ('Beige', 'Black', 'Blue', 'Brown', 'Burgundy', 'Green', 'Grey', 'Light blue', 'Navy',
            'Orange', 'Pattern', 'Pink', 'Purple', 'Red', 'Stripes', 'White', 'Yellow')
    );

-- Keep in step with internal/service/colours/colours.go.
WITH rules (swatch, tier, words) AS (
    VALUES
        ('Stripes', 0, 'stripe[sd]?|pinstripe[sd]?|breton'),
        ('Pattern', 0, 'pattern(ed)?|print(ed)?|floral|check(ed)?|plaid|tartan|camo(uflage)?|paisley|polka|dot(s|ted)?|multi[ -]?colou?r(ed)?|leopard|houndstooth|gingham|argyle|tie[ -]?dye'),
        ('Light blue', 1, '(light|pale|sky|baby|powder|ice)[ -]?blue|cornflower'),
        ('Navy', 1, 'navy|dark[ -]?blue|midnight'),
        ('Burgundy', 1, 'burgundy|maroon|wine|oxblood|claret|bordeaux|merlot'),
        ('Beige', 2, 'beige|ecru|stone|sand|cream|oatmeal|khaki|taupe|nude'),
        ('Black', 2, 'black|jet|onyx'),
        ('Blue', 2, 'blue|indigo|denim|cobalt|teal|turquoise'),
        ('Brown', 2, 'brown|camel|tan|chocolate|coffee|mocha|cognac|chestnut|tobacco|walnut'),
        ('Green', 2, 'green|olive|sage|mint|emerald|lime|moss'),
        ('Grey', 2, 'gr[ae]y|charcoal|slate|silver|graphite|marl'),
        ('Orange', 2, 'orange|rust|terracotta|coral|peach|amber|copper'),
        ('Pink', 2, 'pink|blush|rose|fuchsia|magenta|salmon'),
        ('Purple', 2, 'purple|lilac|lavender|violet|plum|mauve|aubergine'),
        ('Red', 2, 'red|scarlet|crimson|cherry|ruby|brick'),
        ('White', 2, 'white|ivory|snow|chalk'),
        ('Yellow', 2, 'yellow|mustard|lemon|gold(en)?|ochre')
),
hits AS (
    SELECT DISTINCT ON (i.id) i.id, r.swatch
    FROM items i
    CROSS JOIN rules r
    CROSS JOIN LATERAL (SELECT regexp_instr(i.color, '\y(?:' || r.words || ')\y', 1, 1, 0, 'i') AS pos) m
    WHERE i.color IS NOT NULL AND m.pos > 0
    ORDER BY i.id, r.tier, m.pos
)
UPDATE items SET color_swatch = hits.swatch FROM hits WHERE items.id = hits.id;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP COLUMN IF EXISTS color_swatch;
-- +goose StatementEnd
