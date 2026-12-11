-- name: CreateOutfit :one
INSERT INTO outfits (user_id, name, description, occasion)
VALUES (@user_id, @name, @description, sqlc.narg(occasion))
RETURNING *;

-- name: ListOutfits :many
SELECT * FROM outfits
WHERE sqlc.narg(occasion)::text IS NULL OR occasion = sqlc.narg(occasion)::text
ORDER BY created_at DESC;

-- name: GetOutfit :one
SELECT * FROM outfits WHERE id = $1;

-- name: DeleteOutfit :exec
DELETE FROM outfits WHERE id = $1;

-- name: AddItemToOutfit :exec
INSERT INTO outfit_items (outfit_id, item_id, position)
VALUES ($1, $2, $3)
ON CONFLICT (outfit_id, item_id) DO UPDATE SET position = EXCLUDED.position;

-- name: GetOutfitItems :many
SELECT i.* FROM items i JOIN outfit_items oi ON i.id = oi.item_id WHERE oi.outfit_id = $1 ORDER BY oi.position ASC, i.id ASC;

-- name: UpdateOutfit :one
WITH updated AS (
    UPDATE outfits
    SET name = @name, description = @description, occasion = sqlc.narg(occasion), updated_at = now()
    WHERE id = @id
    RETURNING *
), removed AS (
    DELETE FROM outfit_items oi
    USING updated
    WHERE oi.outfit_id = updated.id AND NOT (oi.item_id = ANY(@item_ids::uuid[]))
), added AS (
    INSERT INTO outfit_items (outfit_id, item_id, position)
    SELECT updated.id, unnest(@item_ids::uuid[]), unnest(@positions::int[])
    FROM updated
    ON CONFLICT (outfit_id, item_id) DO UPDATE SET position = EXCLUDED.position
)
SELECT * FROM updated;

-- name: GetOutfitWearStats :one
SELECT COUNT(*)::int AS worn_count, MAX(worn_on)::date AS last_worn
FROM outfit_days
WHERE outfit_id = @outfit_id AND status = 'worn';
