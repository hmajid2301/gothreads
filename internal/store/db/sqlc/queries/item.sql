-- name: CreateItem :one
INSERT INTO items (
    user_id, name, description, category, brand, color, size, image_url
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: GetItem :one
SELECT sqlc.embed(i), u.laundry_threshold
FROM items i
JOIN users u ON u.id = i.user_id
WHERE i.id = $1;

-- name: ListItems :many
SELECT sqlc.embed(i), u.laundry_threshold
FROM items i
JOIN users u ON u.id = i.user_id
ORDER BY i.created_at DESC;

-- name: UpdateItem :one
UPDATE items
SET
    name = $2,
    description = $3,
    category = $4,
    brand = $5,
    color = $6,
    size = $7,
    image_url = COALESCE($8, image_url),
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteItem :exec
DELETE FROM items
WHERE id = $1;
