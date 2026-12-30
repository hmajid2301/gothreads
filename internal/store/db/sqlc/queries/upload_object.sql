-- name: RecordUploadObject :exec
INSERT INTO upload_objects (key, user_id, job_id, role)
VALUES (sqlc.arg(key), app_current_user_id(), sqlc.arg(job_id), sqlc.arg(role));

-- name: AdoptUploadCandidate :execrows
UPDATE upload_objects SET state = 'adopted', updated_at = now()
WHERE key = sqlc.arg(key) AND job_id = sqlc.arg(job_id) AND state = 'owned' AND role = 'candidate';

-- name: ClaimUploadOriginal :exec
INSERT INTO upload_objects (key, user_id, job_id, role, state)
VALUES (sqlc.arg(key), sqlc.arg(user_id), sqlc.arg(job_id), 'original', 'claimed_for_delete')
ON CONFLICT (key) DO NOTHING;

-- name: ClaimJobUploadOriginals :execrows
UPDATE upload_objects SET state = 'claimed_for_delete', updated_at = now()
WHERE job_id = sqlc.arg(job_id) AND role = 'original' AND state = 'owned';

-- name: ReleaseUploadCandidate :execrows
UPDATE upload_objects o SET state = 'claimed_for_delete', updated_at = now()
WHERE o.key = sqlc.arg(key) AND o.state = 'owned' AND o.role = 'candidate'
  AND NOT EXISTS (SELECT 1 FROM items i WHERE i.image_url = '/images/' || o.key)
  AND NOT EXISTS (SELECT 1 FROM item_photos p WHERE p.image_url = '/images/' || o.key)
  AND NOT EXISTS (SELECT 1 FROM item_repair_photos rp WHERE rp.image_url = '/images/' || o.key);

-- name: SettleOrphanUploadCandidate :one
UPDATE upload_objects o SET
    state = CASE
        WHEN EXISTS (SELECT 1 FROM items i WHERE i.image_url = '/images/' || o.key)
          OR EXISTS (SELECT 1 FROM item_photos p WHERE p.image_url = '/images/' || o.key)
          OR EXISTS (SELECT 1 FROM item_repair_photos rp WHERE rp.image_url = '/images/' || o.key)
        THEN 'adopted' ELSE 'claimed_for_delete' END,
    updated_at = now()
FROM upload_objects src
LEFT JOIN jobs j ON j.id = src.job_id
WHERE src.key = o.key AND o.key = sqlc.arg(key) AND o.state = 'owned'
  AND ((o.role = 'candidate' AND public.upload_candidate_orphaned(j.id IS NULL, j.status, j.payload->>'retried_as', j.failure_confirmed))
    OR (o.role = 'replacement' AND o.updated_at < now() - interval '1 hour'))
RETURNING o.state;

-- name: AdoptReplacementImage :execrows
UPDATE upload_objects SET state = 'adopted', updated_at = now()
WHERE key = sqlc.arg(key) AND role = 'replacement' AND state = 'owned';

-- name: RetireItemImage :exec
UPDATE upload_objects o SET state = 'claimed_for_delete', updated_at = now()
WHERE o.key = sqlc.arg(key) AND o.role IN ('candidate', 'replacement') AND o.state = 'adopted'
  AND NOT EXISTS (SELECT 1 FROM items i WHERE i.image_url = '/images/' || o.key)
  AND NOT EXISTS (SELECT 1 FROM item_photos p WHERE p.image_url = '/images/' || o.key)
  AND NOT EXISTS (SELECT 1 FROM item_repair_photos rp WHERE rp.image_url = '/images/' || o.key);

-- name: MarkUploadObjectDeleted :execrows
UPDATE upload_objects SET state = 'deleted', last_error = NULL, updated_at = now()
WHERE key = sqlc.arg(key) AND state = 'claimed_for_delete';

-- name: RecordUploadObjectDeleteFailure :exec
UPDATE upload_objects
SET delete_attempts = delete_attempts + 1, last_error = sqlc.arg(last_error), updated_at = now()
WHERE key = sqlc.arg(key) AND state = 'claimed_for_delete';

-- name: GetUploadObjectState :one
SELECT state FROM upload_objects WHERE key = sqlc.arg(key);

-- name: AdoptUploadOriginalForRetry :execrows
UPDATE upload_objects o SET job_id = sqlc.arg(new_job_id), updated_at = now()
FROM jobs j
WHERE o.key = sqlc.arg(key) AND o.state = 'owned' AND o.role = 'original'
  AND o.job_id = sqlc.arg(old_job_id) AND j.id = o.job_id
  AND j.status IN ('failed', 'needs_help') AND j.updated_at >= now() - interval '7 days';

-- name: ClaimExpiredUploadOriginal :execrows
UPDATE upload_objects o SET state = 'claimed_for_delete', updated_at = now()
WHERE o.key = sqlc.arg(key) AND o.state = 'owned' AND o.role = 'original'
  -- Rechecked against o.job_id so a Retry that moved the original to its replacement wins the race.
  AND (o.job_id IS NULL OR EXISTS (
      SELECT 1 FROM jobs j
      WHERE j.id = o.job_id AND public.upload_original_expired(false, j.status, j.payload->>'retried_as', j.updated_at)
  ));

-- name: SpareReferencedUploadObject :execrows
UPDATE upload_objects SET state = 'adopted', updated_at = now()
WHERE key = sqlc.arg(key) AND state = 'claimed_for_delete' AND public.image_key_in_use(sqlc.arg(key));

-- name: ListReferencedImageKeys :many
SELECT k::text AS key FROM public.list_referenced_image_keys() AS k;
