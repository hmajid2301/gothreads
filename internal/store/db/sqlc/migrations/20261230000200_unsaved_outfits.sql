-- +goose Up
-- +goose StatementBegin
ALTER TABLE outfits NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_days NO FORCE ROW LEVEL SECURITY;
ALTER TABLE items NO FORCE ROW LEVEL SECURITY;

ALTER TABLE outfits ADD COLUMN saved BOOLEAN NOT NULL DEFAULT true;

-- The outfits 20261230000100 made for days' own pieces share its transaction's timestamp, and only those still carry its '<Outfit> (D Mon)' name.
UPDATE outfits o SET saved = false
FROM goose_db_version v
WHERE v.version_id = 20261230000100 AND v.is_applied
    AND v.tstamp IN (o.created_at AT TIME ZONE current_setting('TimeZone'), o.created_at AT TIME ZONE 'UTC')
    AND o.name ~ ' \(\d{1,2} [A-Z][a-z]{2}\)$'
    AND NOT o.is_draft;

DELETE FROM outfits o
WHERE NOT o.saved AND NOT EXISTS (SELECT 1 FROM outfit_days d WHERE d.outfit_id = o.id);

WITH pieces AS (
    SELECT oi.outfit_id, i.name, oi.position,
        coalesce(array_position(ARRAY['Outerwear', 'Tops', 'Dresses', 'Bottoms', 'Shoes', 'Accessories'], i.category), 7) AS rank,
        coalesce(i.outdoor_layer,
            (i.category = 'Accessories' AND i.accessory_type IN ('Scarf', 'Gloves', 'Hat'))
            OR (i.category = 'Outerwear' AND i.outerwear_type IN ('Jacket', 'Coat', 'Raincoat'))) AS outdoor
    FROM outfit_items oi
    JOIN outfits u ON u.id = oi.outfit_id AND NOT u.saved
    JOIN items i ON i.id = oi.item_id
), kept AS (
    SELECT p.* FROM pieces p
    WHERE NOT p.outdoor OR NOT EXISTS (SELECT 1 FROM pieces q WHERE q.outfit_id = p.outfit_id AND NOT q.outdoor)
), ranked AS (
    SELECT k.*, row_number() OVER (PARTITION BY k.outfit_id ORDER BY k.rank, k.position) AS ord FROM kept k
)
UPDATE outfits o SET name = named.name
FROM (SELECT outfit_id, string_agg(name, ' + ' ORDER BY ord) AS name FROM ranked WHERE ord <= 2 GROUP BY outfit_id) named
WHERE o.id = named.outfit_id;

CREATE FUNCTION outfit_days_drop_unsaved_outfit() RETURNS trigger
LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.outfit_id = OLD.outfit_id THEN
        RETURN NULL;
    END IF;
    DELETE FROM outfits o
    WHERE o.id = OLD.outfit_id AND NOT o.saved
        AND NOT EXISTS (SELECT 1 FROM outfit_days d WHERE d.outfit_id = OLD.outfit_id);
    RETURN NULL;
END
$fn$;

CREATE CONSTRAINT TRIGGER outfit_days_drop_unsaved_outfit
AFTER UPDATE OF outfit_id OR DELETE ON outfit_days
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION outfit_days_drop_unsaved_outfit();

ALTER TABLE outfits FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_days FORCE ROW LEVEL SECURITY;
ALTER TABLE items FORCE ROW LEVEL SECURITY;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS outfit_days_drop_unsaved_outfit ON outfit_days;
DROP FUNCTION IF EXISTS outfit_days_drop_unsaved_outfit();
ALTER TABLE outfits DROP COLUMN saved;
-- +goose StatementEnd
