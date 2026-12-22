-- name: CreateShareLink :one
INSERT INTO share_links (user_id, token, label, expires_at, outfit_id, password_hash, show_sizes)
SELECT sqlc.arg(user_id), sqlc.arg(token), sqlc.narg(label), sqlc.narg(expires_at), sqlc.narg(outfit_id), sqlc.narg(password_hash), sqlc.arg(show_sizes)
WHERE EXISTS (SELECT 1 FROM outfits o WHERE o.id = sqlc.narg(outfit_id)::uuid AND NOT o.is_draft)
RETURNING *;

-- name: GetOutfitName :one
SELECT name FROM outfits WHERE id = $1;

-- name: ListShareLinks :many
SELECT sqlc.embed(s), o.name AS outfit_name
FROM share_links s
LEFT JOIN outfits o ON o.id = s.outfit_id
WHERE s.user_id = app_current_user_id()
ORDER BY s.created_at DESC;

-- name: ListShareLinksForOutfit :many
SELECT sqlc.embed(s), o.name AS outfit_name
FROM share_links s
LEFT JOIN outfits o ON o.id = s.outfit_id
WHERE s.user_id = app_current_user_id() AND s.outfit_id = $1
ORDER BY s.created_at DESC;

-- name: ListShareLinkCollageItems :many
SELECT s.id AS share_link_id, i.id, i.name, i.category, i.image_url
FROM share_links s
JOIN outfit_items oi ON oi.outfit_id = s.outfit_id
JOIN items i ON i.id = oi.item_id
WHERE s.user_id = app_current_user_id()
ORDER BY s.id, oi.position ASC, i.id ASC;

-- name: DeleteShareLink :execrows
DELETE FROM share_links WHERE id = $1;

-- name: GetShareOwner :one
SELECT u.id, u.name, s.outfit_id, s.password_hash, s.show_sizes
FROM share_links s
JOIN users u ON u.id = s.user_id
WHERE s.token = NULLIF(current_setting('app.share_token', true), '')
  AND (s.expires_at IS NULL OR s.expires_at > now());
