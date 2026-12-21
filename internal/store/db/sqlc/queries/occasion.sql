-- name: ListOccasions :many
SELECT id, name, archived_at FROM occasions ORDER BY lower(name);

-- name: EnsureOccasion :one
INSERT INTO occasions (user_id, name)
VALUES (app_current_user_id(), sqlc.arg(name)::text)
ON CONFLICT (user_id, lower(name)) DO UPDATE SET archived_at = NULL
RETURNING id, name, archived_at;

-- name: RenameOccasion :one
UPDATE occasions SET name = sqlc.arg(name)::text
WHERE id = sqlc.arg(id)::uuid
RETURNING id, name, archived_at;

-- name: ArchiveOccasion :one
UPDATE occasions SET archived_at = COALESCE(archived_at, now())
WHERE id = sqlc.arg(id)::uuid
RETURNING id, name, archived_at;

-- name: ListOccasionWearCounts :many
SELECT o.id, o.name, o.archived_at, COUNT(*)::int AS worn_count
FROM outfit_day_occasions dox
JOIN occasions o ON o.id = dox.occasion_id
JOIN outfit_days d ON d.user_id = dox.user_id AND d.worn_on = dox.worn_on
WHERE d.status = 'worn' AND d.worn_on >= sqlc.arg(from_day)::date
GROUP BY o.id, o.name, o.archived_at
ORDER BY worn_count DESC, lower(o.name);

-- name: ListOutfitOccasionCounts :many
SELECT o.id, o.name, o.archived_at, COUNT(*)::int AS worn_count
FROM outfit_day_occasions dox
JOIN occasions o ON o.id = dox.occasion_id
JOIN outfit_days d ON d.user_id = dox.user_id AND d.worn_on = dox.worn_on
WHERE d.status = 'worn' AND d.outfit_id = sqlc.arg(outfit_id)::uuid
GROUP BY o.id, o.name, o.archived_at
ORDER BY worn_count DESC, lower(o.name);

-- name: ListOutfitDayOccasions :many
SELECT dox.worn_on, o.id, o.name, o.archived_at
FROM outfit_day_occasions dox
JOIN occasions o ON o.id = dox.occasion_id
WHERE dox.worn_on BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
ORDER BY dox.worn_on, lower(o.name);

-- name: OutfitDayExists :one
SELECT EXISTS (SELECT 1 FROM outfit_days WHERE worn_on = sqlc.arg(worn_on)::date);

-- name: DeleteOutfitDayOccasions :exec
DELETE FROM outfit_day_occasions WHERE worn_on = sqlc.arg(worn_on)::date;

-- name: InsertOutfitDayOccasions :exec
INSERT INTO outfit_day_occasions (user_id, worn_on, occasion_id)
SELECT d.user_id, d.worn_on, o.id
FROM outfit_days d
JOIN occasions o ON o.id = ANY(sqlc.arg(occasion_ids)::uuid[])
WHERE d.worn_on = sqlc.arg(worn_on)::date
ON CONFLICT DO NOTHING;

-- name: DeleteOccasions :exec
DELETE FROM occasions;

-- name: ExportOccasions :many
SELECT id, name, archived_at FROM occasions ORDER BY lower(name), id;
