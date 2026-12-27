-- name: LockUnresolvedUploadJob :one
SELECT id FROM jobs
WHERE id = sqlc.arg(job_id)::uuid AND user_id = sqlc.arg(user_id)::uuid
  AND river_job_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(river_job_id)::bigint, 0)
  AND kind IN ('item.analyze_upload', 'item.import_link', 'item.photo')
  AND status IN ('pending', 'queued', 'processing', 'retrying', 'failed')
  AND result IS NULL AND resource_id IS NULL
  AND COALESCE(payload->>'retried_as', '') = ''
FOR UPDATE SKIP LOCKED;

-- name: LockUploadRiverState :one
SELECT state::text FROM river_job WHERE id = $1 FOR SHARE SKIP LOCKED;

-- name: ApplyUploadReconcileRule :one
WITH decision AS (
    SELECT id, public.upload_reconcile_rule(status, NULLIF(sqlc.arg(river_state)::text, ''),
        COALESCE(payload->>'fail_reason', '') = 'blocked', needs_operator_at IS NOT NULL, failure_confirmed)::text AS rule
    FROM jobs WHERE id = sqlc.arg(job_id)::uuid AND status <> 'cancelled'
)
UPDATE jobs j SET
    status = CASE WHEN d.rule IN ('retrying', 'failed', 'needs_help') THEN d.rule::job_status ELSE j.status END,
    error_message = CASE d.rule
        WHEN 'retrying' THEN NULL
        WHEN 'failed' THEN COALESCE(j.error_message, 'Could not finish processing this upload.')
        WHEN 'needs_help' THEN COALESCE(j.error_message, 'This shop blocks automatic reading.')
        ELSE j.error_message
    END,
    needs_operator_at = CASE WHEN d.rule IN ('river_missing', 'river_completed_without_result') THEN now() END,
    operator_reason = CASE WHEN d.rule IN ('river_missing', 'river_completed_without_result') THEN d.rule END,
    failure_confirmed = CASE
        WHEN d.rule = 'failed' THEN true
        WHEN d.rule IN ('retrying', 'needs_help') THEN false
        ELSE j.failure_confirmed
    END,
    updated_at = now()
FROM decision d WHERE j.id = d.id AND d.rule IS NOT NULL
RETURNING d.rule;
