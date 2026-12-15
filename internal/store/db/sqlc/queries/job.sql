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

-- name: ListRecentJobsByKinds :many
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
WHERE j.user_id = $1 AND j.kind = ANY(sqlc.arg(kinds)::text[])
ORDER BY j.created_at DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: UpdateJobPayload :exec
UPDATE jobs SET payload = $2, updated_at = now() WHERE id = $1;

-- name: ClaimImportRetry :execrows
UPDATE jobs
SET payload = jsonb_set(payload, '{retried_as}', to_jsonb(sqlc.arg(retried_as)::text)), updated_at = now()
WHERE id = sqlc.arg(id)::uuid
  AND kind = 'item.import_link'
  AND status = 'failed'
  AND coalesce(payload->>'retried_as', '') = '';

-- name: DeleteJob :exec
DELETE FROM jobs WHERE id = $1;

-- name: GetJob :one
SELECT * FROM jobs WHERE id = $1 AND user_id = $2;

-- name: GetItemJob :one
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
WHERE j.id = $1 AND j.user_id = $2;
