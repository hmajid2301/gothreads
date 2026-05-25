-- name: CreateOutfit :one
INSERT INTO outfits (user_id, name, description)
VALUES ($1, $2, $3)
RETURNING *;

-- name: ListOutfits :many
SELECT * FROM outfits ORDER BY created_at DESC;

-- name: GetOutfit :one
SELECT * FROM outfits WHERE id = $1;

-- name: DeleteOutfit :exec
DELETE FROM outfits WHERE id = $1;

-- name: AddItemToOutfit :exec
INSERT INTO outfit_items (outfit_id, item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: GetOutfitItems :many
SELECT i.* FROM items i JOIN outfit_items oi ON i.id = oi.item_id WHERE oi.outfit_id = $1 ORDER BY i.category;
