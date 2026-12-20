-- +goose Up
-- +goose StatementBegin

CREATE FUNCTION public.trip_item_in_plan(trip_id uuid, item_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM public.trip_look_items li
        JOIN public.trips t ON t.id = li.trip_id
        WHERE li.trip_id = trip_item_in_plan.trip_id AND li.item_id = trip_item_in_plan.item_id
          AND NOT EXISTS (
              SELECT 1 FROM public.outfit_days od WHERE od.user_id = t.user_id AND od.worn_on = li.look_date
          )
    ) OR EXISTS (
        SELECT 1 FROM public.trips t
        JOIN public.outfit_days od ON od.user_id = t.user_id AND od.worn_on BETWEEN t.depart_on AND t.return_on
        JOIN public.items i ON i.id = trip_item_in_plan.item_id AND i.archived_at IS NULL
        WHERE t.id = trip_item_in_plan.trip_id
          AND CASE WHEN EXISTS (
                  SELECT 1 FROM public.outfit_day_items di WHERE di.user_id = od.user_id AND di.worn_on = od.worn_on
              )
              THEN EXISTS (
                  SELECT 1 FROM public.outfit_day_items di
                  WHERE di.user_id = od.user_id AND di.worn_on = od.worn_on AND di.item_id = trip_item_in_plan.item_id
              )
              ELSE EXISTS (
                  SELECT 1 FROM public.outfit_items oi
                  WHERE oi.outfit_id = od.outfit_id AND oi.item_id = trip_item_in_plan.item_id
              )
          END
    );
$$;

-- +goose StatementEnd

-- +goose Down
DROP FUNCTION public.trip_item_in_plan(uuid, uuid);
