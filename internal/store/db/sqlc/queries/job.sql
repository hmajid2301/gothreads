-- name: CreateJob :one
INSERT INTO jobs (
    user_id, kind, label, status, payload, error_message
) VALUES (
    $1, $2, $3, $4, $5, sqlc.narg(error_message)
)
RETURNING *;

-- name: SetJobQueued :one
UPDATE jobs
SET
    river_job_id = $2,
    status = CASE WHEN status = 'pending' THEN 'queued'::job_status ELSE status END,
    error_message = CASE WHEN status = 'pending' THEN NULL ELSE error_message END,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: MarkJobProcessing :one
UPDATE jobs
SET
    status = 'processing',
    error_message = NULL,
    updated_at = NOW()
WHERE id = $1 AND status <> 'completed' AND COALESCE(payload->>'retried_as', '') = ''
RETURNING *;

-- name: LockItemJob :one
SELECT * FROM jobs
WHERE id = $1 AND user_id = $2 AND kind = $3
FOR UPDATE;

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
WHERE id = $1 AND status <> 'completed' AND COALESCE(payload->>'retried_as', '') = ''
RETURNING *;

-- name: MarkJobOutcome :one
UPDATE jobs
SET
    status = sqlc.arg(status)::job_status,
    error_message = sqlc.narg(error_message),
    updated_at = NOW()
WHERE id = sqlc.arg(id) AND status <> 'completed' AND COALESCE(payload->>'retried_as', '') = ''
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
UPDATE jobs SET payload = jobs.payload || sqlc.arg(payload)::jsonb, updated_at = now()
WHERE id = $1 AND status <> 'completed' AND COALESCE(jobs.payload->>'retried_as', '') = '';

-- name: ClaimImportRetry :execrows
UPDATE jobs
SET payload = jsonb_set(payload, '{retried_as}', to_jsonb(sqlc.arg(retried_as)::text)), updated_at = now()
WHERE id = sqlc.arg(id)::uuid
  AND user_id = sqlc.arg(user_id)::uuid
  AND kind = 'item.import_link'
  AND status IN ('failed', 'needs_help')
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

-- name: ListJobsForWants :many
SELECT DISTINCT ON (want_id, j.status = 'completed') j.*, COALESCE(j.resource_id, (j.payload->>'want_id')::uuid)::uuid AS want_id
FROM jobs j
WHERE j.kind = sqlc.arg(kind)::text
  AND COALESCE(j.resource_id, (j.payload->>'want_id')::uuid) = ANY(sqlc.arg(want_ids)::uuid[])
ORDER BY want_id, j.status = 'completed', j.created_at DESC;
