-- name: CreateOutfit :one
INSERT INTO outfits (user_id, name, description, occasion)
VALUES (@user_id, @name, @description, sqlc.narg(occasion))
RETURNING *;

-- name: ListOutfits :many
-- A null occasion lists every outfit.
SELECT * FROM outfits
WHERE sqlc.narg(occasion)::text IS NULL OR occasion = sqlc.narg(occasion)::text
ORDER BY created_at DESC;

-- name: GetOutfit :one
SELECT * FROM outfits WHERE id = $1;

-- name: DeleteOutfit :exec
DELETE FROM outfits WHERE id = $1;

-- name: AddItemToOutfit :exec
INSERT INTO outfit_items (outfit_id, item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: GetOutfitItems :many
SELECT i.* FROM items i JOIN outfit_items oi ON i.id = oi.item_id WHERE oi.outfit_id = $1 ORDER BY i.category;

-- name: UpdateOutfit :one
-- Replaces the outfit's details and item set in one statement. The item CTEs
-- only touch the outfit the UPDATE matched, so RLS on outfits guards them.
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
    INSERT INTO outfit_items (outfit_id, item_id)
    SELECT updated.id, unnest(@item_ids::uuid[]) FROM updated
    ON CONFLICT DO NOTHING
)
SELECT * FROM updated;
