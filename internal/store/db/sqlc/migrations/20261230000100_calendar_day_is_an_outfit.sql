-- +goose Up
-- +goose StatementBegin
ALTER TABLE outfit_days NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfits NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_tags NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_items NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_worn_items NO FORCE ROW LEVEL SECURITY;
ALTER TABLE wear_history NO FORCE ROW LEVEL SECURITY;
ALTER TABLE items NO FORCE ROW LEVEL SECURITY;

CREATE TEMP TABLE migrated_piece_sets (user_id uuid NOT NULL, ids uuid[] NOT NULL, outfit_id uuid NOT NULL) ON COMMIT DROP;

DO $$
DECLARE
    piece RECORD;
    target uuid;
BEGIN
    FOR piece IN
        WITH effective AS (
            SELECT d.id AS entry_id, d.user_id, d.worn_on, d.outfit_id, d.created_at,
                CASE WHEN d.status = 'worn' THEN coalesce(
                    (SELECT array_agg(DISTINCT wi.item_id ORDER BY wi.item_id) FROM outfit_day_worn_items wi WHERE wi.user_id = d.user_id AND wi.entry_id = d.id),
                    (SELECT array_agg(DISTINCT w.item_id ORDER BY w.item_id) FROM wear_history w WHERE w.user_id = d.user_id AND w.calendar_entry_id = d.id)
                ) ELSE
                    (SELECT array_agg(DISTINCT di.item_id ORDER BY di.item_id) FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id)
                END AS ids
            FROM outfit_days d
        )
        SELECT e.* FROM effective e
        WHERE e.ids IS NOT NULL
            AND e.ids <> ARRAY(SELECT oi.item_id FROM outfit_items oi WHERE oi.outfit_id = e.outfit_id ORDER BY oi.item_id)
        ORDER BY e.user_id, e.worn_on, e.created_at, e.entry_id
    LOOP
        target := NULL;
        SELECT m.outfit_id INTO target FROM migrated_piece_sets m WHERE m.user_id = piece.user_id AND m.ids = piece.ids;

        IF target IS NULL THEN
            SELECT o.id INTO target FROM outfits o
            WHERE o.user_id = piece.user_id AND NOT o.is_draft
                AND piece.ids = ARRAY(SELECT oi.item_id FROM outfit_items oi WHERE oi.outfit_id = o.id ORDER BY oi.item_id)
                AND NOT EXISTS (
                    SELECT 1 FROM outfit_items oi JOIN items i ON i.id = oi.item_id
                    WHERE oi.outfit_id = o.id AND i.archived_at IS NOT NULL
                )
            ORDER BY (SELECT max(d.worn_on) FROM outfit_days d WHERE d.outfit_id = o.id AND d.status = 'worn') DESC NULLS LAST,
                o.created_at DESC, o.id DESC
            LIMIT 1;
        END IF;

        IF target IS NULL THEN
            INSERT INTO outfits (user_id, name, seasons)
            SELECT o.user_id, format('%s (%s)', o.name, to_char(piece.worn_on, 'FMDD Mon')), o.seasons
            FROM outfits o WHERE o.id = piece.outfit_id
            RETURNING id INTO target;

            INSERT INTO outfit_tags (user_id, outfit_id, tag)
            SELECT t.user_id, target, t.tag FROM outfit_tags t WHERE t.outfit_id = piece.outfit_id;

            INSERT INTO outfit_items (outfit_id, item_id, position)
            SELECT target, p.item_id, (row_number() OVER (
                ORDER BY coalesce(
                    (SELECT oi.position FROM outfit_items oi WHERE oi.outfit_id = piece.outfit_id AND oi.item_id = p.item_id),
                    (SELECT wi.position FROM outfit_day_worn_items wi WHERE wi.entry_id = piece.entry_id AND wi.item_id = p.item_id),
                    (SELECT di.position FROM outfit_day_items di WHERE di.entry_id = piece.entry_id AND di.item_id = p.item_id),
                    2147483647
                ), p.item_id
            ) - 1)::int
            FROM unnest(piece.ids) AS p(item_id);

            INSERT INTO migrated_piece_sets (user_id, ids, outfit_id) VALUES (piece.user_id, piece.ids, target);
        END IF;

        UPDATE outfit_days SET outfit_id = target, updated_at = NOW() WHERE id = piece.entry_id;
    END LOOP;
END
$$;

CREATE OR REPLACE FUNCTION public.trip_item_in_plan(trip_id uuid, item_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $fn$
    SELECT EXISTS (
        SELECT 1 FROM public.trip_look_items li JOIN public.trips t ON t.id = li.trip_id
        WHERE li.trip_id = trip_item_in_plan.trip_id AND li.item_id = trip_item_in_plan.item_id
          AND NOT EXISTS (SELECT 1 FROM public.outfit_days d WHERE d.user_id = t.user_id AND d.worn_on = li.look_date)
    ) OR EXISTS (
        SELECT 1 FROM public.trips t
        JOIN public.outfit_days d ON d.user_id = t.user_id AND d.worn_on BETWEEN t.depart_on AND t.return_on
        JOIN public.items i ON i.id = trip_item_in_plan.item_id AND i.archived_at IS NULL
        JOIN public.outfit_items oi ON oi.outfit_id = d.outfit_id AND oi.item_id = i.id
        WHERE t.id = trip_item_in_plan.trip_id
    );
$fn$;

DROP POLICY IF EXISTS outfit_day_worn_items_owner ON outfit_day_worn_items;
DROP TABLE outfit_day_worn_items;
DROP POLICY IF EXISTS outfit_day_items_owner ON outfit_day_items;
DROP TABLE outfit_day_items;

ALTER TABLE outfit_days FORCE ROW LEVEL SECURITY;
ALTER TABLE outfits FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_tags FORCE ROW LEVEL SECURITY;
ALTER TABLE wear_history FORCE ROW LEVEL SECURITY;
ALTER TABLE items FORCE ROW LEVEL SECURITY;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE TABLE outfit_day_items (
    user_id UUID NOT NULL,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 0,
    entry_id UUID NOT NULL,
    PRIMARY KEY (user_id, entry_id, item_id),
    FOREIGN KEY (user_id, entry_id) REFERENCES outfit_days (user_id, id) ON DELETE CASCADE
);
ALTER TABLE outfit_day_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_items FORCE ROW LEVEL SECURITY;
CREATE POLICY outfit_day_items_owner ON outfit_day_items USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON outfit_day_items TO gothreads_app_user;

CREATE TABLE outfit_day_worn_items (
    user_id UUID NOT NULL,
    entry_id UUID NOT NULL,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, entry_id, item_id),
    FOREIGN KEY (user_id, entry_id) REFERENCES outfit_days (user_id, id) ON DELETE CASCADE
);
CREATE INDEX outfit_day_worn_items_item_idx ON outfit_day_worn_items (item_id);
ALTER TABLE outfit_day_worn_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_worn_items FORCE ROW LEVEL SECURITY;
CREATE POLICY outfit_day_worn_items_owner ON outfit_day_worn_items USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON outfit_day_worn_items TO gothreads_app_user;

CREATE OR REPLACE FUNCTION public.trip_item_in_plan(trip_id uuid, item_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $fn$
    SELECT EXISTS (
        SELECT 1 FROM public.trip_look_items li JOIN public.trips t ON t.id = li.trip_id
        WHERE li.trip_id = trip_item_in_plan.trip_id AND li.item_id = trip_item_in_plan.item_id
          AND NOT EXISTS (SELECT 1 FROM public.outfit_days d WHERE d.user_id = t.user_id AND d.worn_on = li.look_date)
    ) OR EXISTS (
        SELECT 1 FROM public.trips t
        JOIN public.outfit_days d ON d.user_id = t.user_id AND d.worn_on BETWEEN t.depart_on AND t.return_on
        JOIN public.items i ON i.id = trip_item_in_plan.item_id AND i.archived_at IS NULL
        WHERE t.id = trip_item_in_plan.trip_id
          AND CASE WHEN EXISTS (SELECT 1 FROM public.outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id)
              THEN EXISTS (SELECT 1 FROM public.outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id AND di.item_id = i.id)
              ELSE EXISTS (SELECT 1 FROM public.outfit_items oi WHERE oi.outfit_id = d.outfit_id AND oi.item_id = i.id)
          END
    );
$fn$;
-- +goose StatementEnd
