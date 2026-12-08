-- name: CreateShareLink :one
INSERT INTO share_links (user_id, token_hash, label, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListShareLinks :many
SELECT * FROM share_links ORDER BY created_at DESC;

-- name: DeleteShareLink :execrows
DELETE FROM share_links WHERE id = $1;

-- name: GetShareOwner :one
SELECT id, name FROM users WHERE id = app_share_owner_id();
