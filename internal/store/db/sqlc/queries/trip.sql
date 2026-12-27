-- name: CreateTrip :one
INSERT INTO trips (user_id, destination, depart_on, return_on, bag, shoe_cap, prompt, latitude, longitude)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListTrips :many
SELECT * FROM trips WHERE user_id = $1 ORDER BY depart_on DESC, id;

-- name: GetTrip :one
SELECT * FROM trips WHERE id = $1 AND user_id = $2;

-- name: LockTrip :one
-- Account deletion locks the owner before cascading through wardrobe items and trips.
WITH owner AS MATERIALIZED (
    SELECT u.id FROM users u WHERE u.id = sqlc.arg(user_id) AND u.id = app_current_user_id() FOR KEY SHARE
)
SELECT t.* FROM trips t JOIN owner ON t.user_id = owner.id
WHERE t.id = sqlc.arg(id) FOR UPDATE OF t;

-- name: DeleteTrip :execrows
WITH owner AS MATERIALIZED (
    SELECT u.id FROM users u WHERE u.id = sqlc.arg(user_id) AND u.id = app_current_user_id() FOR KEY SHARE
)
DELETE FROM trips t USING owner WHERE t.id = sqlc.arg(id) AND t.user_id = owner.id;

-- name: UpdateTripSettings :one
UPDATE trips
SET destination = $1, depart_on = $2, return_on = $3, bag = $4,
    shoe_cap = $5, prompt = $6, latitude = $7, longitude = $8, plan_version = plan_version + 1
WHERE id = $9 AND user_id = $10
RETURNING *;

-- name: TripWouldDropLooks :one
SELECT EXISTS (
    SELECT 1 FROM trip_look_items li
    JOIN items i ON i.id = li.item_id AND i.user_id = sqlc.arg(user_id)
    WHERE li.trip_id = sqlc.arg(trip_id)
      AND li.look_date NOT BETWEEN sqlc.arg(depart_on)::date AND sqlc.arg(return_on)::date
);

-- name: DropTripLooksOutsideDates :exec
DELETE FROM trip_looks
WHERE trip_looks.trip_id = sqlc.arg(trip_id)
  AND look_date NOT BETWEEN sqlc.arg(depart_on)::date AND sqlc.arg(return_on)::date;

-- name: DropTripLooksOnCalendarDay :exec
DELETE FROM trip_looks l USING trips t
WHERE l.trip_id = t.id AND t.user_id = app_current_user_id() AND l.look_date = $1;

-- name: DropShadowedTripLooks :exec
DELETE FROM trip_looks l USING trips t, outfit_days od
WHERE l.trip_id = $1 AND t.id = l.trip_id
    AND od.user_id = t.user_id AND od.worn_on = l.look_date;

-- name: PruneTripItems :exec
WITH plan AS MATERIALIZED (
    SELECT li.trip_id, li.item_id
    FROM trip_look_items li
    JOIN trips t ON t.id = li.trip_id
    WHERE li.trip_id = ANY(ARRAY[sqlc.arg(trip_id)::uuid])
        AND NOT EXISTS (SELECT 1 FROM outfit_days od WHERE od.user_id = t.user_id AND od.worn_on = li.look_date)
    UNION
    SELECT t.id, effective.item_id
    FROM trips t
    JOIN outfit_days od ON od.user_id = t.user_id AND od.worn_on BETWEEN t.depart_on AND t.return_on
    CROSS JOIN LATERAL (
        SELECT di.item_id FROM outfit_day_items di
        WHERE di.user_id = od.user_id AND di.entry_id = od.id
        UNION ALL
        SELECT oi.item_id FROM outfit_items oi
        WHERE oi.outfit_id = od.outfit_id
            AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = od.user_id AND di.entry_id = od.id)
    ) effective
    JOIN items pi ON pi.id = effective.item_id AND pi.archived_at IS NULL
    WHERE t.id = ANY(ARRAY[sqlc.arg(trip_id)::uuid])
)
DELETE FROM trip_items ti
WHERE ti.trip_id = sqlc.arg(trip_id) AND NOT ti.extra
    AND NOT EXISTS (SELECT 1 FROM plan WHERE plan.item_id = ti.item_id);

-- name: BumpTripPlanVersion :one
UPDATE trips SET plan_version = plan_version + 1 WHERE id = $1 AND user_id = $2 RETURNING *;

-- name: GetTripOutfit :one
SELECT o.name, ARRAY(SELECT oi.item_id FROM outfit_items oi WHERE oi.outfit_id = o.id)::uuid[] AS item_ids
FROM outfits o WHERE o.id = sqlc.arg(outfit_id) AND o.user_id = sqlc.arg(user_id) AND NOT o.is_draft;

-- name: GetTripDraftJob :one
SELECT * FROM jobs WHERE id = $1 AND user_id = $2 AND kind = 'trip.suggest';

-- name: ListTripDraftWardrobe :many
SELECT id, user_id, name, category, color, fit_level, image_url, in_wash, at_repair, repair_due_on FROM items WHERE user_id = $1 AND archived_at IS NULL ORDER BY id;

-- name: LockTripDraftWardrobeItems :many
SELECT id, (archived_at IS NULL)::boolean AS active FROM items
WHERE user_id = sqlc.arg(user_id) AND id = ANY(sqlc.arg(item_ids)::uuid[])
ORDER BY id FOR SHARE;

-- name: LockTripWardrobeItems :many
SELECT id FROM items
WHERE user_id = sqlc.arg(user_id) AND id = ANY(sqlc.arg(item_ids)::uuid[])
ORDER BY id FOR KEY SHARE;

-- name: ListTripItemIDs :many
SELECT item_id FROM trip_items WHERE trip_id = $1;

-- name: AddTripItems :exec
INSERT INTO trip_items (trip_id, item_id)
SELECT sqlc.arg(trip_id), unnest(sqlc.arg(item_ids)::uuid[])
ON CONFLICT (trip_id, item_id) DO NOTHING;

-- name: DeleteTripLook :exec
DELETE FROM trip_looks WHERE trip_id = $1 AND look_date = $2;

-- name: AddTripLook :exec
INSERT INTO trip_looks (trip_id, look_date, title) VALUES ($1, $2, $3);

-- name: AddTripLookItems :exec
INSERT INTO trip_look_items (trip_id, look_date, item_id)
SELECT sqlc.arg(trip_id), sqlc.arg(look_date), unnest(sqlc.arg(item_ids)::uuid[]);

-- name: SetTripItemExtra :exec
INSERT INTO trip_items (trip_id, item_id, extra) VALUES ($1, $2, $3)
ON CONFLICT (trip_id, item_id) DO UPDATE SET extra = EXCLUDED.extra;

-- name: AddTripExtras :exec
INSERT INTO trip_items (trip_id, item_id, extra, packed)
SELECT @trip_id, unnest(@item_ids::uuid[]), true, @packed
ON CONFLICT (trip_id, item_id) DO UPDATE
SET extra = true, packed = trip_items.packed OR (EXCLUDED.packed AND NOT trip_items.worn);

-- name: SetTripItemPacking :execrows
UPDATE trip_items ti SET worn = sqlc.arg(worn), packed = sqlc.arg(packed)
WHERE ti.trip_id = sqlc.arg(trip_id) AND ti.item_id = sqlc.arg(item_id)
  AND EXISTS (SELECT 1 FROM items i WHERE i.id = ti.item_id AND i.user_id = sqlc.arg(user_id))
  AND (ti.extra OR trip_item_in_plan(ti.trip_id, ti.item_id));

-- name: SetTripItemPacked :execrows
UPDATE trip_items ti SET packed = sqlc.arg(packed)
WHERE ti.trip_id = sqlc.arg(trip_id) AND ti.item_id = sqlc.arg(item_id) AND NOT ti.worn
  AND EXISTS (SELECT 1 FROM items i WHERE i.id = ti.item_id AND i.user_id = sqlc.arg(user_id))
  AND (ti.extra OR trip_item_in_plan(ti.trip_id, ti.item_id));

-- name: ListTripDays :many
SELECT l.trip_id, l.look_date, l.title, array_agg(li.item_id ORDER BY li.item_id)::uuid[] AS item_ids
FROM trip_looks l
JOIN trip_look_items li USING (trip_id, look_date)
JOIN items i ON i.id = li.item_id AND i.user_id = sqlc.arg(user_id)
WHERE l.trip_id = ANY(sqlc.arg(trip_ids)::uuid[])
GROUP BY l.trip_id, l.look_date, l.title
ORDER BY l.trip_id, l.look_date;

-- name: ListCalendarDaysInRange :many
SELECT od.worn_on, od.outfit_id, o.name AS outfit_name, od.status,
    COALESCE(array_agg(i.id ORDER BY i.id) FILTER (WHERE i.id IS NOT NULL), '{}')::uuid[] AS item_ids
FROM outfit_days od
JOIN outfits o ON o.id = od.outfit_id
LEFT JOIN LATERAL (
    SELECT di.item_id FROM outfit_day_items di
    WHERE di.user_id = od.user_id AND di.entry_id = od.id
    UNION ALL
    SELECT oi.item_id FROM outfit_items oi
    WHERE oi.outfit_id = od.outfit_id
        AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = od.user_id AND di.entry_id = od.id)
) effective ON true
LEFT JOIN items i ON i.id = effective.item_id AND i.user_id = od.user_id AND i.archived_at IS NULL
WHERE od.worn_on BETWEEN @from_day::date AND @to_day::date
GROUP BY od.id, o.name
ORDER BY od.worn_on, od.created_at, od.id;

-- name: ListTripCalendarDays :many
SELECT t.id AS trip_id, od.worn_on, od.outfit_id, o.name AS outfit_name, od.status,
    COALESCE(array_agg(i.id ORDER BY i.id) FILTER (WHERE i.id IS NOT NULL), '{}')::uuid[] AS item_ids
FROM trips t
JOIN outfit_days od ON od.user_id = t.user_id AND od.worn_on BETWEEN t.depart_on AND t.return_on
JOIN outfits o ON o.id = od.outfit_id
LEFT JOIN LATERAL (
    SELECT di.item_id FROM outfit_day_items di
    WHERE di.user_id = od.user_id AND di.entry_id = od.id
    UNION ALL
    SELECT oi.item_id FROM outfit_items oi
    WHERE oi.outfit_id = od.outfit_id
        AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = od.user_id AND di.entry_id = od.id)
) effective ON true
LEFT JOIN items i ON i.id = effective.item_id AND i.user_id = od.user_id AND i.archived_at IS NULL
WHERE t.user_id = sqlc.arg(user_id) AND t.id = ANY(sqlc.arg(trip_ids)::uuid[])
GROUP BY t.id, od.id, o.name
ORDER BY t.id, od.worn_on, od.created_at, od.id;

-- name: FindOutfitByExactItems :one
SELECT o.id, o.name FROM outfits o
WHERE o.user_id = @user_id AND NOT o.is_draft
    AND ARRAY(SELECT oi.item_id FROM outfit_items oi WHERE oi.outfit_id = o.id ORDER BY oi.item_id)
        = ARRAY(SELECT id FROM unnest(@item_ids::uuid[]) AS id ORDER BY id)
ORDER BY o.updated_at DESC, o.id
LIMIT 1;

-- name: ClosestOutfits :many
SELECT o.id, o.name, count(*)::int AS shared, cardinality(@item_ids::uuid[])::int AS total
FROM outfits o JOIN outfit_items oi ON oi.outfit_id = o.id
WHERE o.user_id = @user_id AND NOT o.is_draft AND oi.item_id = ANY(@item_ids::uuid[])
GROUP BY o.id
HAVING count(*) >= 2 AND count(*) * 2 >= cardinality(@item_ids::uuid[])
ORDER BY shared DESC, o.updated_at DESC, o.id
LIMIT 1;

-- name: DeleteTripDayDraft :exec
DELETE FROM trip_day_drafts WHERE trip_id = $1 AND day = $2;

-- name: GetTripDayDraft :one
SELECT d.outfit_id FROM trip_day_drafts d
JOIN trips t ON t.id = d.trip_id AND t.user_id = sqlc.arg(user_id)
WHERE d.trip_id = sqlc.arg(trip_id) AND d.day = sqlc.arg(day);

-- name: UpsertTripDayDraft :exec
INSERT INTO trip_day_drafts (trip_id, day, outfit_id) VALUES ($1, $2, $3)
ON CONFLICT (trip_id, day) DO UPDATE SET outfit_id = EXCLUDED.outfit_id;

-- name: DeleteTripDayDraftOutfit :exec
DELETE FROM outfits o USING trip_day_drafts d
WHERE d.outfit_id = o.id AND o.is_draft AND d.trip_id = $1 AND d.day = $2;

-- name: DeleteTripDraftOutfits :exec
DELETE FROM outfits o USING trip_day_drafts d
WHERE d.outfit_id = o.id AND o.is_draft AND d.trip_id = $1;

-- name: DropTripDayDraftsOnCalendarDay :exec
WITH links AS (
    DELETE FROM trip_day_drafts d USING trips t
    WHERE d.trip_id = t.id AND t.user_id = app_current_user_id() AND d.day = $1
    RETURNING d.outfit_id
)
DELETE FROM outfits o USING links WHERE o.id = links.outfit_id AND o.is_draft;

-- name: GetCalendarDayOutfit :one
SELECT outfit_id FROM outfit_days WHERE user_id = @user_id AND worn_on = @worn_on
ORDER BY is_main DESC, created_at, id LIMIT 1;

-- name: GetTripDayMoveDetails :one
SELECT d.photo_url, d.label,
    ARRAY(SELECT di.item_id FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id ORDER BY di.position, di.item_id)::uuid[] AS swaps,
    ARRAY(SELECT oc.occasion_id FROM outfit_day_occasions oc WHERE oc.user_id = d.user_id AND oc.entry_id = d.id)::uuid[] AS occasions
FROM outfit_days d WHERE d.user_id = $1 AND d.worn_on = $2
ORDER BY d.is_main DESC, d.created_at, d.id LIMIT 1;

-- name: TripDayIsConfirmed :one
SELECT EXISTS (SELECT 1 FROM outfit_days WHERE user_id = @user_id AND worn_on = @worn_on);

-- name: ListTripPieces :many
WITH plan AS MATERIALIZED (
    SELECT li.trip_id, li.item_id
    FROM trip_look_items li
    JOIN trips t ON t.id = li.trip_id
    WHERE li.trip_id = ANY(sqlc.arg(trip_ids)::uuid[])
        AND NOT EXISTS (SELECT 1 FROM outfit_days od WHERE od.user_id = t.user_id AND od.worn_on = li.look_date)
    UNION
    SELECT t.id, effective.item_id
    FROM trips t
    JOIN outfit_days od ON od.user_id = t.user_id AND od.worn_on BETWEEN t.depart_on AND t.return_on
    CROSS JOIN LATERAL (
        SELECT di.item_id FROM outfit_day_items di
        WHERE di.user_id = od.user_id AND di.entry_id = od.id
        UNION ALL
        SELECT oi.item_id FROM outfit_items oi
        WHERE oi.outfit_id = od.outfit_id
            AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = od.user_id AND di.entry_id = od.id)
    ) effective
    JOIN items pi ON pi.id = effective.item_id AND pi.archived_at IS NULL
    WHERE t.id = ANY(sqlc.arg(trip_ids)::uuid[])
)
SELECT sqlc.embed(ti), sqlc.embed(i),
    COALESCE(i.laundry_threshold, c.threshold, u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND c.threshold IS NULL)::bool AS laundry_inherited
FROM trip_items ti
JOIN items i ON i.id = ti.item_id AND i.user_id = sqlc.arg(user_id)
JOIN users u ON u.id = i.user_id
LEFT JOIN category_laundry_thresholds c ON c.user_id = i.user_id AND c.category = i.category
WHERE ti.trip_id = ANY(sqlc.arg(trip_ids)::uuid[])
  AND (ti.extra OR EXISTS (SELECT 1 FROM plan WHERE plan.trip_id = ti.trip_id AND plan.item_id = ti.item_id))
ORDER BY ti.trip_id, i.category, i.name, i.id;

-- name: ListMissingTripPieceItems :many
SELECT sqlc.embed(i), COALESCE(i.laundry_threshold, c.threshold, u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND c.threshold IS NULL)::bool AS laundry_inherited
FROM items i JOIN users u ON u.id = i.user_id
LEFT JOIN category_laundry_thresholds c ON c.user_id = i.user_id AND c.category = i.category
WHERE i.user_id = app_current_user_id() AND i.id = ANY(@item_ids::uuid[]) AND i.archived_at IS NULL
ORDER BY i.category, i.name, i.id;

-- name: TripOverlaps :one
SELECT id, destination FROM trips
WHERE user_id = @user_id AND id <> @exclude_id AND depart_on <= @return_on AND return_on >= @depart_on
ORDER BY depart_on, id
LIMIT 1;

-- name: SetTripItemLaundryIgnored :execrows
UPDATE trip_items ti SET laundry_ignored = true
WHERE ti.trip_id = sqlc.arg(trip_id) AND ti.item_id = sqlc.arg(item_id)
  AND EXISTS (SELECT 1 FROM items i WHERE i.id = ti.item_id AND i.user_id = sqlc.arg(user_id));

-- name: CountPlannedWears :many
SELECT effective.item_id, count(*)::int AS wears
FROM outfit_days od
CROSS JOIN LATERAL (
    SELECT di.item_id FROM outfit_day_items di
    WHERE di.user_id = od.user_id AND di.entry_id = od.id
    UNION ALL
    SELECT oi.item_id FROM outfit_items oi
    WHERE oi.outfit_id = od.outfit_id
        AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = od.user_id AND di.entry_id = od.id)
) effective
WHERE od.user_id = sqlc.arg(user_id) AND od.status = 'planned'
    AND od.worn_on BETWEEN @from_day::date AND @to_day::date
GROUP BY effective.item_id;

-- name: TripsNeedingWashPrompt :many
SELECT t.id, t.destination,
    array_agg(DISTINCT i.id ORDER BY i.id)::uuid[] AS item_ids
FROM trips t
JOIN outfit_days od ON od.user_id = t.user_id AND od.status = 'worn'
    AND od.worn_on BETWEEN t.depart_on AND t.return_on
CROSS JOIN LATERAL (
    SELECT di.item_id FROM outfit_day_items di
    WHERE di.user_id = od.user_id AND di.entry_id = od.id
    UNION ALL
    SELECT oi.item_id FROM outfit_items oi
    WHERE oi.outfit_id = od.outfit_id
        AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = od.user_id AND di.entry_id = od.id)
) effective
JOIN items i ON i.id = effective.item_id AND i.user_id = t.user_id AND i.archived_at IS NULL
WHERE t.user_id = sqlc.arg(user_id) AND NOT t.wash_prompt_dismissed
    AND t.return_on < @today::date AND t.return_on >= @since::date
GROUP BY t.id, t.destination, t.return_on
ORDER BY t.return_on DESC, t.id
LIMIT 1;

-- name: DismissTripWashPrompt :execrows
UPDATE trips SET wash_prompt_dismissed = true
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: ListTripSpans :many
SELECT id, destination, depart_on, return_on FROM trips
WHERE user_id = sqlc.arg(user_id) AND depart_on <= @to_day::date AND return_on >= @from_day::date
ORDER BY depart_on, id;

-- name: ListTripPieceFlags :many
SELECT ti.trip_id, ti.item_id, ti.packed, ti.worn
FROM trip_items ti
JOIN items i ON i.id = ti.item_id AND i.user_id = sqlc.arg(user_id)
WHERE ti.trip_id = ANY(sqlc.arg(trip_ids)::uuid[])
ORDER BY ti.trip_id, ti.item_id;
