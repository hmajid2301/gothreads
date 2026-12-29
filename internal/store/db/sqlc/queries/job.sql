-- name: CreateJob :one
INSERT INTO jobs (
    user_id, kind, label, status, payload, error_message, resource_type, resource_id, failure_confirmed
) VALUES (
    $1, $2, $3, $4, $5, sqlc.narg(error_message), sqlc.narg(resource_type), sqlc.narg(resource_id), sqlc.arg(failure_confirmed)
)
RETURNING *;

-- name: SetJobQueued :one
UPDATE jobs
SET
    river_job_id = $2,
    failure_confirmed = false,
    status = CASE WHEN status = 'pending' THEN 'queued'::job_status ELSE status END,
    error_message = CASE WHEN status = 'pending' THEN NULL ELSE error_message END,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: MarkJobProcessing :one
UPDATE jobs
SET
    status = 'processing',
    failure_confirmed = false,
    needs_operator_at = NULL,
    operator_reason = NULL,
    error_message = NULL,
    updated_at = NOW()
WHERE id = $1 AND status NOT IN ('completed', 'cancelled') AND COALESCE(payload->>'retried_as', '') = ''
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
    failure_confirmed = false,
    needs_operator_at = NULL,
    operator_reason = NULL,
    error_message = NULL,
    updated_at = NOW()
WHERE id = $1 AND status <> 'cancelled'
RETURNING *;

-- name: MarkJobFailed :one
UPDATE jobs
SET
    status = 'failed',
    error_message = $2,
    updated_at = NOW()
WHERE id = $1 AND status NOT IN ('completed', 'cancelled') AND COALESCE(payload->>'retried_as', '') = ''
RETURNING *;

-- name: MarkJobOutcome :one
UPDATE jobs
SET
    status = sqlc.arg(status)::job_status,
    failure_confirmed = sqlc.arg(status)::job_status = 'failed',
    needs_operator_at = NULL,
    operator_reason = NULL,
    error_message = sqlc.narg(error_message),
    updated_at = NOW()
WHERE id = sqlc.arg(id) AND status NOT IN ('completed', 'cancelled') AND COALESCE(payload->>'retried_as', '') = ''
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
    j.needs_operator_at,
    i.name AS item_name,
    i.category AS item_category,
    i.brand AS item_brand,
    i.image_url AS item_image_url,
    EXISTS (
        SELECT 1 FROM upload_objects o
        WHERE o.job_id = j.id AND o.role = 'original' AND o.state = 'owned'
          AND NOT public.upload_original_expired(false, j.status, j.payload->>'retried_as', j.updated_at)
    )::boolean AS photo_retryable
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
    j.needs_operator_at,
    i.name AS item_name,
    i.category AS item_category,
    i.brand AS item_brand,
    i.image_url AS item_image_url,
    EXISTS (
        SELECT 1 FROM upload_objects o
        WHERE o.job_id = j.id AND o.role = 'original' AND o.state = 'owned'
          AND NOT public.upload_original_expired(false, j.status, j.payload->>'retried_as', j.updated_at)
    )::boolean AS photo_retryable
FROM jobs j
LEFT JOIN items i ON i.id = j.resource_id
WHERE j.user_id = $1 AND j.kind = ANY(sqlc.arg(kinds)::text[])
  AND (NOT sqlc.arg(exclude_background_removal)::boolean OR NOT (j.payload ? 'existing_photo_url'))
ORDER BY j.created_at DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: UpdateJobPayload :exec
UPDATE jobs SET payload = jobs.payload || sqlc.arg(payload)::jsonb, updated_at = now()
WHERE id = $1 AND status NOT IN ('completed', 'cancelled') AND COALESCE(jobs.payload->>'retried_as', '') = '';

-- name: ClaimJobRetry :execrows
UPDATE jobs
SET payload = jsonb_set(payload, '{retried_as}', to_jsonb(sqlc.arg(retried_as)::text)), updated_at = now()
WHERE id = sqlc.arg(id)::uuid
  AND user_id = sqlc.arg(user_id)::uuid
  AND kind = sqlc.arg(kind)::text
  AND status IN ('failed', 'needs_help')
  AND needs_operator_at IS NULL
  AND coalesce(payload->>'retried_as', '') = '';

-- name: DeleteJob :exec
DELETE FROM jobs WHERE id = $1;

-- name: GetJob :one
SELECT * FROM jobs WHERE id = $1 AND user_id = $2;

-- name: CancelAIJob :one
WITH target AS (
    SELECT j.id, j.status, j.river_job_id,
        j.status NOT IN ('completed', 'cancelled')
            AND NOT (j.status = 'failed' AND (r.id IS NULL OR r.finalized_at IS NOT NULL)) AS can_cancel
    FROM jobs j
    LEFT JOIN river_job r ON r.id = j.river_job_id
    WHERE j.id = sqlc.arg(id)::uuid AND j.user_id = sqlc.arg(user_id)::uuid AND j.kind = sqlc.arg(kind)::text
      AND CASE j.kind
        WHEN 'outfit.rate' THEN j.resource_id = sqlc.arg(resource_id)::uuid
        WHEN 'outfit.suggest' THEN true
        WHEN 'wishlist.buy_check' THEN COALESCE(j.resource_id, (j.payload->>'want_id')::uuid) = sqlc.arg(resource_id)::uuid
        WHEN 'item.fit' THEN EXISTS (
            SELECT 1 FROM item_fit_checks f WHERE f.job_id = j.id AND f.item_id = sqlc.arg(resource_id)::uuid AND f.status <> 'saved'
        )
        ELSE false
      END
    FOR UPDATE OF j
), updated AS (
    UPDATE jobs j SET
        status = CASE WHEN t.can_cancel THEN 'cancelled'::job_status ELSE j.status END,
        payload = j.payload || '{"ai_dismissed":true}'::jsonb,
        failure_confirmed = CASE WHEN t.can_cancel THEN false ELSE j.failure_confirmed END,
        needs_operator_at = CASE WHEN t.can_cancel THEN NULL ELSE j.needs_operator_at END,
        operator_reason = CASE WHEN t.can_cancel THEN NULL ELSE j.operator_reason END,
        error_message = CASE WHEN t.can_cancel THEN NULL ELSE j.error_message END,
        updated_at = now()
    FROM target t WHERE j.id = t.id AND t.status <> 'cancelled'
    RETURNING j.id
)
SELECT t.river_job_id FROM target t WHERE t.can_cancel AND EXISTS (SELECT 1 FROM updated)
UNION ALL
SELECT NULL::bigint FROM target t WHERE NOT t.can_cancel;

-- name: GetCurrentOutfitRatingAttempt :one
SELECT sqlc.embed(j),
    (j.status IN ('pending', 'queued', 'processing') AND (r.id IS NULL OR r.finalized_at IS NOT NULL))::boolean AS interrupted
FROM jobs j
LEFT JOIN river_job r ON r.id = j.river_job_id
WHERE j.user_id = sqlc.arg(user_id) AND j.resource_id = sqlc.arg(outfit_id)::uuid
  AND j.resource_type = 'outfit' AND j.kind = 'outfit.rate' AND NOT (j.payload ? 'ai_dismissed')
ORDER BY (j.status IN ('pending', 'queued', 'processing') AND r.id IS NOT NULL AND r.finalized_at IS NULL) DESC,
    j.created_at DESC, j.id DESC
LIMIT 1;

-- name: ListCompletedOutfitRatings :many
SELECT * FROM jobs
WHERE user_id = sqlc.arg(user_id) AND resource_id = sqlc.arg(outfit_id)::uuid
  AND resource_type = 'outfit' AND kind = 'outfit.rate' AND status = 'completed' AND NOT (payload ? 'ai_dismissed')
ORDER BY updated_at DESC, id DESC;

-- name: ListCompletedRatingsForOutfits :many
SELECT * FROM jobs
WHERE user_id = sqlc.arg(user_id) AND resource_id = ANY(sqlc.arg(outfit_ids)::uuid[])
  AND resource_type = 'outfit' AND kind = 'outfit.rate' AND status = 'completed' AND NOT (payload ? 'ai_dismissed')
ORDER BY resource_id, updated_at DESC, id DESC;

-- name: ListRecentOutfitRatingActivity :many
SELECT o.id AS outfit_id, o.name, o.is_draft,
    latest.status::job_status AS status, latest.updated_at::timestamptz AS updated_at
FROM (
    SELECT DISTINCT ON (j.resource_id) j.resource_id,
        CASE WHEN j.status IN ('pending', 'queued', 'processing') AND (r.id IS NULL OR r.finalized_at IS NOT NULL)
            THEN 'failed'::job_status ELSE j.status END AS status,
        GREATEST(j.updated_at, r.finalized_at) AS updated_at
    FROM jobs j
    LEFT JOIN river_job r ON r.id = j.river_job_id
    WHERE j.user_id = sqlc.arg(user_id) AND j.kind = 'outfit.rate' AND j.resource_type = 'outfit'
      AND (j.status = 'cancelled' OR NOT (j.payload ? 'ai_dismissed'))
    ORDER BY j.resource_id, (j.status IN ('pending', 'queued', 'processing') AND r.id IS NOT NULL AND r.finalized_at IS NULL) DESC,
        j.created_at DESC, j.id DESC
) latest
JOIN outfits o ON o.id = latest.resource_id AND o.user_id = sqlc.arg(user_id)
ORDER BY (latest.status IN ('pending', 'queued', 'processing')) DESC, latest.updated_at DESC, o.id DESC
LIMIT sqlc.arg(row_limit)::int;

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
    j.needs_operator_at,
    i.name AS item_name,
    i.category AS item_category,
    i.brand AS item_brand,
    i.image_url AS item_image_url,
    EXISTS (
        SELECT 1 FROM upload_objects o
        WHERE o.job_id = j.id AND o.role = 'original' AND o.state = 'owned'
          AND NOT public.upload_original_expired(false, j.status, j.payload->>'retried_as', j.updated_at)
    )::boolean AS photo_retryable
FROM jobs j
LEFT JOIN items i ON i.id = j.resource_id
WHERE j.id = $1 AND j.user_id = $2;

-- name: ListJobsForWants :many
SELECT DISTINCT ON (want_id, j.status = 'completed') j.*, COALESCE(j.resource_id, (j.payload->>'want_id')::uuid)::uuid AS want_id
FROM jobs j
WHERE j.kind = sqlc.arg(kind)::text AND (j.status = 'cancelled' OR NOT (j.payload ? 'ai_dismissed'))
  AND COALESCE(j.resource_id, (j.payload->>'want_id')::uuid) = ANY(sqlc.arg(want_ids)::uuid[])
ORDER BY want_id, j.status = 'completed', j.created_at DESC;
