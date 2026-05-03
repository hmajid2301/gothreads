-- name: GetUserByOAuthSub :one
SELECT *
FROM users
WHERE oauth_subject = $1;

-- name: GetUserByEmail :one
SELECT *
FROM users
WHERE email = $1;

-- name: UpsertUser :one
INSERT INTO users (email, name, oauth_subject, oauth_provider, is_approved, is_admin)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (oauth_subject) DO UPDATE SET email = $1, name = $2, updated_at = NOW()
RETURNING *;

-- name: CreateItem :one
INSERT INTO items (
    user_id, name, description, category, brand, color, size, image_url
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: GetItem :one
SELECT *
FROM items
WHERE id = $1;

-- name: ListItems :many
SELECT *
FROM items
ORDER BY created_at DESC;

-- name: UpdateItem :one
UPDATE items
SET
    name = $2,
    description = $3,
    category = $4,
    brand = $5,
    color = $6,
    size = $7,
    image_url = $8,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteItem :exec
DELETE FROM items
WHERE id = $1;
