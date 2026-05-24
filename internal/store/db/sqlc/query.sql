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
    image_url = COALESCE($8, image_url),
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: DeleteItem :exec
DELETE FROM items
WHERE id = $1;

-- name: CreateJob :one
INSERT INTO jobs (
    user_id, kind, label, status, payload
) VALUES (
    $1, $2, $3, $4, $5
)
RETURNING *;

-- name: SetJobQueued :one
UPDATE jobs
SET
    river_job_id = $2,
    status = 'queued',
    error_message = NULL,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: MarkJobProcessing :one
UPDATE jobs
SET
    status = 'processing',
    error_message = NULL,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: MarkJobCompleted :one
UPDATE jobs
SET
    status = 'completed',
    result = $2,
    resource_type = $3,
    resource_id = $4,
    error_message = NULL,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: MarkJobFailed :one
UPDATE jobs
SET
    status = 'failed',
    error_message = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: ListRecentJobsByKind :many
SELECT
    j.id,
    j.user_id,
    j.kind,
    j.label,
    j.status,
    j.river_job_id,
    j.payload,
    j.result,
    j.error_message,
    j.resource_type,
    j.resource_id,
    j.created_at,
    j.updated_at,
    i.name AS item_name,
    i.category AS item_category,
    i.brand AS item_brand,
    i.image_url AS item_image_url
FROM jobs j
LEFT JOIN items i ON i.id = j.resource_id
WHERE j.user_id = $1 AND j.kind = $2
ORDER BY j.created_at DESC
LIMIT $3;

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
