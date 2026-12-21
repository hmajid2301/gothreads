-- +goose Up
ALTER TABLE outfit_day_items NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_occasions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_days NO FORCE ROW LEVEL SECURITY;
ALTER TABLE wear_history NO FORCE ROW LEVEL SECURITY;

ALTER TABLE outfit_days ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE outfit_days ADD COLUMN label text CHECK (label = btrim(label) AND char_length(label) BETWEEN 1 AND 40);
ALTER TABLE outfit_day_items ADD COLUMN entry_id uuid;
ALTER TABLE outfit_day_occasions ADD COLUMN entry_id uuid;
ALTER TABLE wear_history ADD COLUMN calendar_entry_id uuid;

UPDATE outfit_day_items i SET entry_id = d.id
FROM outfit_days d WHERE i.user_id = d.user_id AND i.worn_on = d.worn_on;
UPDATE outfit_day_occasions o SET entry_id = d.id
FROM outfit_days d WHERE o.user_id = d.user_id AND o.worn_on = d.worn_on;
UPDATE wear_history w SET calendar_entry_id = d.id
FROM outfit_days d
WHERE w.user_id = d.user_id AND w.worn_on = d.worn_on AND w.source = 'calendar' AND d.status = 'worn';

ALTER TABLE outfit_day_items DROP CONSTRAINT outfit_day_items_user_id_worn_on_fkey, DROP CONSTRAINT outfit_day_items_pkey;
ALTER TABLE outfit_day_occasions DROP CONSTRAINT outfit_day_occasions_user_id_worn_on_fkey, DROP CONSTRAINT outfit_day_occasions_pkey;
ALTER TABLE outfit_days DROP CONSTRAINT outfit_days_pkey, ADD PRIMARY KEY (id), ADD UNIQUE (user_id, id);
CREATE INDEX outfit_days_user_date_order_idx ON outfit_days (user_id, worn_on, created_at, id);
ALTER TABLE outfit_day_items DROP COLUMN worn_on, ALTER COLUMN entry_id SET NOT NULL,
    ADD PRIMARY KEY (user_id, entry_id, item_id),
    ADD FOREIGN KEY (user_id, entry_id) REFERENCES outfit_days (user_id, id) ON DELETE CASCADE;
ALTER TABLE outfit_day_occasions DROP COLUMN worn_on, ALTER COLUMN entry_id SET NOT NULL,
    ADD PRIMARY KEY (user_id, entry_id, occasion_id),
    ADD FOREIGN KEY (user_id, entry_id) REFERENCES outfit_days (user_id, id) ON DELETE CASCADE;
ALTER TABLE wear_history ADD FOREIGN KEY (user_id, calendar_entry_id)
    REFERENCES outfit_days (user_id, id) ON DELETE SET NULL (calendar_entry_id);
CREATE INDEX wear_history_calendar_entry_idx ON wear_history (calendar_entry_id) WHERE calendar_entry_id IS NOT NULL;

ALTER TABLE outfit_day_items FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_occasions FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_days FORCE ROW LEVEL SECURITY;
ALTER TABLE wear_history FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.trip_item_in_plan(trip_id uuid, item_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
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
$$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE outfit_day_items NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_occasions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_days NO FORCE ROW LEVEL SECURITY;

ALTER TABLE outfit_day_items ADD COLUMN worn_on date;
ALTER TABLE outfit_day_occasions ADD COLUMN worn_on date;
UPDATE outfit_day_items i SET worn_on = d.worn_on FROM outfit_days d WHERE i.user_id = d.user_id AND i.entry_id = d.id;
UPDATE outfit_day_occasions o SET worn_on = d.worn_on FROM outfit_days d WHERE o.user_id = d.user_id AND o.entry_id = d.id;

ALTER TABLE outfit_days ADD UNIQUE (user_id, worn_on);
ALTER TABLE wear_history DROP COLUMN calendar_entry_id;
ALTER TABLE outfit_day_items DROP COLUMN entry_id;
ALTER TABLE outfit_day_occasions DROP COLUMN entry_id;
ALTER TABLE outfit_days DROP COLUMN id, DROP COLUMN label, ADD PRIMARY KEY (user_id, worn_on);
ALTER TABLE outfit_days DROP CONSTRAINT outfit_days_user_id_worn_on_key;
ALTER TABLE outfit_day_items ADD PRIMARY KEY (user_id, worn_on, item_id),
    ADD FOREIGN KEY (user_id, worn_on) REFERENCES outfit_days (user_id, worn_on) ON DELETE CASCADE;
ALTER TABLE outfit_day_occasions ADD PRIMARY KEY (user_id, worn_on, occasion_id),
    ADD FOREIGN KEY (user_id, worn_on) REFERENCES outfit_days (user_id, worn_on) ON DELETE CASCADE;
ALTER TABLE outfit_day_items FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_occasions FORCE ROW LEVEL SECURITY;
ALTER TABLE outfit_days FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.trip_item_in_plan(trip_id uuid, item_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM public.trip_look_items li JOIN public.trips t ON t.id = li.trip_id
        WHERE li.trip_id = trip_item_in_plan.trip_id AND li.item_id = trip_item_in_plan.item_id
          AND NOT EXISTS (SELECT 1 FROM public.outfit_days d WHERE d.user_id = t.user_id AND d.worn_on = li.look_date)
    ) OR EXISTS (
        SELECT 1 FROM public.trips t
        JOIN public.outfit_days d ON d.user_id = t.user_id AND d.worn_on BETWEEN t.depart_on AND t.return_on
        JOIN public.items i ON i.id = trip_item_in_plan.item_id AND i.archived_at IS NULL
        WHERE t.id = trip_item_in_plan.trip_id
          AND CASE WHEN EXISTS (SELECT 1 FROM public.outfit_day_items di WHERE di.user_id = d.user_id AND di.worn_on = d.worn_on)
              THEN EXISTS (SELECT 1 FROM public.outfit_day_items di WHERE di.user_id = d.user_id AND di.worn_on = d.worn_on AND di.item_id = i.id)
              ELSE EXISTS (SELECT 1 FROM public.outfit_items oi WHERE oi.outfit_id = d.outfit_id AND oi.item_id = i.id)
          END
    );
$$;
-- +goose StatementEnd
