-- name: CreateRepair :one
INSERT INTO item_repairs (user_id, item_id, kind, description, cost_minor, currency, done_by, dropped_on, due_on, done_on)
SELECT i.user_id, i.id, @kind, @description, sqlc.narg(cost_minor), sqlc.narg(currency), sqlc.narg(done_by),
       sqlc.narg(dropped_on), sqlc.narg(due_on), sqlc.narg(done_on)
FROM items i
WHERE i.id = @item_id
RETURNING *;

-- name: GetRepair :one
SELECT * FROM item_repairs WHERE id = @id;

-- name: LockRepair :one
SELECT * FROM item_repairs WHERE id = @id FOR UPDATE;

-- name: UpdateRepair :one
UPDATE item_repairs SET
    kind = @kind,
    description = @description,
    cost_minor = sqlc.narg(cost_minor),
    currency = sqlc.narg(currency),
    done_by = sqlc.narg(done_by),
    dropped_on = sqlc.narg(dropped_on),
    due_on = sqlc.narg(due_on),
    done_on = sqlc.narg(done_on),
    updated_at = now()
WHERE id = @id
RETURNING *;

-- name: DeleteRepair :one
DELETE FROM item_repairs WHERE id = @id RETURNING id;

-- name: ListItemRepairs :many
SELECT * FROM item_repairs
WHERE item_id = @item_id
ORDER BY created_at DESC, id DESC;

-- name: ListRepairs :many
SELECT sqlc.embed(r), i.name AS item_name, i.image_url AS item_image_url, i.image_luminance AS item_image_luminance, (i.archived_at IS NOT NULL)::boolean AS item_archived
FROM item_repairs r
JOIN items i ON i.id = r.item_id
WHERE (sqlc.narg(open)::boolean IS NULL OR (r.done_on IS NULL) = sqlc.narg(open)::boolean)
  AND (sqlc.arg(include_archived)::boolean OR i.archived_at IS NULL)
ORDER BY r.created_at DESC, r.id DESC;

-- name: ListRepairPhotos :many
SELECT id, repair_id, stage, image_url, created_at
FROM item_repair_photos
WHERE repair_id = ANY(sqlc.arg(repair_ids)::uuid[])
ORDER BY created_at, id;

-- name: CreateRepairPhoto :one
INSERT INTO item_repair_photos (user_id, repair_id, stage, image_url)
SELECT r.user_id, r.id, @stage, @image_url
FROM item_repairs r
WHERE r.id = @repair_id
  AND (SELECT count(*) FROM item_repair_photos p WHERE p.repair_id = r.id) < sqlc.arg(max_photos)::int
RETURNING id, repair_id, stage, image_url, created_at;

-- name: DeleteRepairPhoto :one
DELETE FROM item_repair_photos
WHERE id = @id AND repair_id = @repair_id
RETURNING image_url;

-- name: SumRepairCostsByItem :many
SELECT item_id, currency::text AS currency, sum(cost_minor)::bigint AS total_minor, count(*)::int AS repairs
FROM item_repairs
WHERE item_id = ANY(sqlc.arg(item_ids)::uuid[]) AND cost_minor IS NOT NULL
GROUP BY item_id, currency
ORDER BY item_id, currency;

-- name: ListRepairCalendarConflicts :many
SELECT d.worn_on, o.name AS outfit_name
FROM outfit_days d
JOIN outfits o ON o.id = d.outfit_id
WHERE d.status = 'planned'
  AND d.worn_on >= sqlc.arg(from_on)::date
  AND (sqlc.narg(until_on)::date IS NULL OR d.worn_on <= sqlc.narg(until_on)::date)
  AND EXISTS (
      SELECT 1 FROM outfit_day_items di
      WHERE di.user_id = d.user_id AND di.entry_id = d.id AND di.item_id = sqlc.arg(item_id)
      UNION ALL
      SELECT 1 FROM outfit_items oi
      WHERE oi.outfit_id = d.outfit_id AND oi.item_id = sqlc.arg(item_id)
        AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id)
  )
ORDER BY d.worn_on, d.id;

-- name: ListRepairCalendarConflictsForItems :many
SELECT m.item_id, d.worn_on, o.name AS outfit_name
FROM outfit_days d
JOIN outfits o ON o.id = d.outfit_id
CROSS JOIN LATERAL (
    SELECT di.item_id
    FROM outfit_day_items di
    WHERE di.user_id = d.user_id AND di.entry_id = d.id AND di.item_id = ANY(sqlc.arg(item_ids)::uuid[])
    UNION
    SELECT oi.item_id
    FROM outfit_items oi
    WHERE oi.outfit_id = d.outfit_id AND oi.item_id = ANY(sqlc.arg(item_ids)::uuid[])
      AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id)
) m
WHERE d.status = 'planned'
  AND d.worn_on >= sqlc.arg(from_on)::date
ORDER BY m.item_id, d.worn_on, d.id;

-- name: ListRepairTripDayConflicts :many
SELECT DISTINCT t.id AS trip_id, t.destination, days.day::date AS day
FROM trips t
JOIN (
    SELECT li.trip_id, li.look_date AS day
    FROM trip_look_items li
    WHERE li.item_id = sqlc.arg(item_id)
    UNION
    SELECT dd.trip_id, dd.day
    FROM trip_day_drafts dd
    JOIN outfit_items oi ON oi.outfit_id = dd.outfit_id
    WHERE oi.item_id = sqlc.arg(item_id)
) days ON days.trip_id = t.id
WHERE days.day >= sqlc.arg(from_on)::date
  AND (sqlc.narg(until_on)::date IS NULL OR days.day <= sqlc.narg(until_on)::date)
ORDER BY day, t.id;

-- name: ListRepairTripBagConflicts :many
SELECT t.id AS trip_id, t.destination, t.depart_on, t.return_on
FROM trips t
JOIN trip_items ti ON ti.trip_id = t.id
WHERE ti.item_id = sqlc.arg(item_id)
  AND t.return_on >= sqlc.arg(from_on)::date
  AND (sqlc.narg(until_on)::date IS NULL OR t.depart_on <= sqlc.narg(until_on)::date)
ORDER BY t.depart_on, t.id;

-- name: ListRepairShops :many
SELECT btrim(done_by)::text AS shop,
       coalesce(array_agg(due_on - dropped_on ORDER BY created_at, id) FILTER (WHERE due_on IS NOT NULL AND dropped_on IS NOT NULL), '{}')::int[] AS turnarounds
FROM item_repairs
WHERE done_by IS NOT NULL AND btrim(done_by) <> '' AND lower(btrim(done_by)) <> 'me'
GROUP BY btrim(done_by)
ORDER BY max(created_at) DESC, btrim(done_by)
LIMIT sqlc.arg(max_shops)::int;

-- name: SumRepairCostByMonth :many
SELECT extract(month FROM done_on)::int AS month, currency::text AS currency, sum(cost_minor)::bigint AS total_minor, count(*)::int AS jobs
FROM item_repairs
WHERE done_on >= sqlc.arg(from_on)::date AND done_on < sqlc.arg(until_on)::date
  AND cost_minor IS NOT NULL AND currency IS NOT NULL
GROUP BY 1, 2
ORDER BY 1, 2;

-- name: SumRepairCostByShop :many
SELECT coalesce(btrim(done_by), '')::text AS shop, currency::text AS currency, sum(cost_minor)::bigint AS total_minor, count(*)::int AS jobs
FROM item_repairs
WHERE done_on >= sqlc.arg(from_on)::date AND done_on < sqlc.arg(until_on)::date
  AND cost_minor IS NOT NULL AND currency IS NOT NULL
GROUP BY 1, 2
ORDER BY 3 DESC, 1, 2;

-- name: ListRepairCareRows :many
SELECT i.id AS item_id, last.done_on::date AS last_done_on,
       (CASE WHEN last.done_on IS NULL THEN i.wear_count
             ELSE (SELECT count(DISTINCT w.worn_on) FROM wear_history w WHERE w.item_id = i.id AND w.worn_on > last.done_on) END)::int AS wears
FROM items i
LEFT JOIN LATERAL (SELECT max(r.done_on) AS done_on FROM item_repairs r WHERE r.item_id = i.id) last ON true
WHERE i.archived_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM item_repairs o WHERE o.item_id = i.id AND o.done_on IS NULL)
ORDER BY i.id;
