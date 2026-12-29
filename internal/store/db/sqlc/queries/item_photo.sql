-- name: LockItemForPhoto :one
SELECT id FROM items WHERE id = $1 FOR NO KEY UPDATE;

-- name: HasPhotoBackgroundSource :one
SELECT EXISTS (
    SELECT 1 FROM items
    WHERE id = sqlc.arg(item_id)::uuid AND user_id = sqlc.arg(user_id)::uuid
      AND (image_url = sqlc.arg(source_url)::text AND image_luminance IS NULL OR (NOT sqlc.arg(cover_only)::boolean AND EXISTS (
          SELECT 1 FROM item_photos WHERE item_id = items.id AND image_url = sqlc.arg(source_url)::text AND photo_luminance IS NULL
      )))
);

-- name: CountPendingItemPhotoJobs :one
SELECT count(*)::int FROM jobs
WHERE user_id = sqlc.arg(user_id)::uuid AND kind = 'item.photo' AND payload->>'item_id' = sqlc.arg(item_id)::text
  AND status IN ('pending', 'queued', 'processing', 'retrying') AND needs_operator_at IS NULL;

-- name: HasActivePhotoBackgroundJob :one
SELECT EXISTS (
    SELECT 1 FROM jobs
    WHERE user_id = sqlc.arg(user_id)::uuid AND id <> sqlc.arg(new_job_id)::uuid
      AND kind = 'item.photo' AND payload->>'item_id' = sqlc.arg(item_id)::text
      AND payload->>'existing_photo_url' = sqlc.arg(source_url)::text
      AND status IN ('pending', 'queued', 'processing', 'retrying') AND needs_operator_at IS NULL
);

-- name: ListPhotoBackgroundReview :many
WITH candidates AS (
    SELECT j.id AS job_id, coalesce(i.id, (j.payload->>'item_id')::uuid)::uuid AS item_id,
        coalesce(i.name, j.payload->>'item_name', '')::text AS item_name, j.created_at,
        coalesce(j.payload->>'background_batch_id', '')::text AS batch_id,
        coalesce(j.payload->>'existing_photo_url', '')::text AS original_url,
        coalesce(j.result->>'photo_url', '')::text AS cutout_url,
        (j.needs_operator_at IS NULL AND j.status IN ('pending', 'queued', 'processing', 'retrying'))::boolean AS pending,
        (j.status = 'completed' AND j.result->>'background_reviewed' IS DISTINCT FROM 'true')::boolean AS ready,
        (j.needs_operator_at IS NOT NULL OR j.status IN ('failed', 'needs_help', 'cancelled'))::boolean AS failed,
        (j.payload ? 'background_batch_sealed' AND NOT (j.payload ? 'background_batch_notified'))::boolean AS has_notice,
        i.image_url AS cover_url
    FROM jobs j
    LEFT JOIN items i ON i.id = CASE WHEN j.kind = 'item.photo' AND j.payload ? 'background_batch_id' THEN (j.payload->>'item_id')::uuid END
    WHERE j.user_id = sqlc.arg(user_id)::uuid AND (i.user_id = j.user_id OR i.id IS NULL) AND j.kind = 'item.photo'
        AND j.payload ? 'background_batch_id'
)
SELECT job_id, item_id, item_name, batch_id, original_url, cutout_url, pending, failed, has_notice,
    coalesce(ready AND original_url <> '' AND cutout_url <> ''
    AND (cover_url = original_url OR EXISTS (SELECT 1 FROM item_photos p WHERE p.item_id = c.item_id AND p.image_url = c.original_url))
    AND (cover_url = cutout_url OR EXISTS (SELECT 1 FROM item_photos p WHERE p.item_id = c.item_id AND p.image_url = c.cutout_url)), false)::boolean AS reviewable
FROM candidates c
WHERE pending OR ready OR failed OR has_notice
ORDER BY created_at DESC, job_id;

-- name: SealPhotoBackgroundBatch :exec
UPDATE jobs SET payload = payload || '{"background_batch_sealed":true}'::jsonb
WHERE user_id = sqlc.arg(user_id)::uuid AND kind = 'item.photo' AND payload->>'background_batch_id' = sqlc.arg(batch_id)::text;

-- name: TakePhotoBackgroundNotice :execrows
UPDATE jobs j SET payload = payload || '{"background_batch_notified":true}'::jsonb
WHERE j.user_id = sqlc.arg(user_id)::uuid AND j.kind = 'item.photo' AND j.payload->>'background_batch_id' = sqlc.arg(batch_id)::text
  AND j.payload ? 'background_batch_sealed' AND NOT (j.payload ? 'background_batch_notified')
  AND NOT EXISTS (
      SELECT 1 FROM jobs active
      WHERE active.user_id = j.user_id AND active.kind = j.kind AND active.payload->>'background_batch_id' = j.payload->>'background_batch_id'
        AND active.status IN ('pending', 'queued', 'processing', 'retrying') AND active.needs_operator_at IS NULL
  );

-- name: MarkPhotoBackgroundReviewed :execrows
UPDATE jobs SET result = jsonb_set(result, '{background_reviewed}', 'true'::jsonb), updated_at = now()
WHERE id = sqlc.arg(job_id)::uuid AND user_id = sqlc.arg(user_id)::uuid AND kind = 'item.photo'
    AND status = 'completed' AND payload ? 'background_batch_id' AND result ? 'photo_url'
    AND result->>'background_reviewed' IS DISTINCT FROM 'true';

-- name: CreateItemPhoto :one
INSERT INTO item_photos (user_id, item_id, image_url)
SELECT i.user_id, i.id, @image_url
FROM items i
WHERE i.id = @item_id
  AND (SELECT count(*) FROM item_photos p WHERE p.item_id = i.id) < sqlc.arg(max_photos)::int
RETURNING id, image_url, created_at;

-- name: ListItemPhotos :many
SELECT id, image_url, created_at, photo_luminance
FROM item_photos
WHERE item_id = @item_id
ORDER BY created_at, id;

-- name: ListItemPhotosByOutfit :many
SELECT ip.item_id, ip.id, ip.image_url
FROM item_photos ip
JOIN outfit_items oi ON oi.item_id = ip.item_id
WHERE oi.outfit_id = @outfit_id
ORDER BY ip.created_at, ip.id;

-- name: CountItemPhotos :one
SELECT count(*)::int FROM item_photos WHERE item_id = @item_id;

-- name: DeleteItemPhoto :one
DELETE FROM item_photos
WHERE id = @id AND item_id = @item_id
RETURNING image_url;

-- name: SwapItemPhotoWithCover :one
WITH target AS (
    SELECT p.id, p.image_url AS photo_url, i.image_url AS cover_url,
        p.photo_luminance, p.photo_luminance_checked_at, i.image_luminance AS cover_luminance, i.image_luminance_checked_at AS cover_luminance_checked_at
    FROM item_photos p
    JOIN items i ON i.id = p.item_id
    WHERE p.id = @id AND p.item_id = @item_id
    FOR UPDATE
),
cover AS (
    UPDATE items i
    SET image_url = t.photo_url, image_luminance = t.photo_luminance, image_luminance_checked_at = t.photo_luminance_checked_at, updated_at = NOW()
    FROM target t
    WHERE i.id = @item_id
    RETURNING i.id
),
removed AS (
    DELETE FROM item_photos p
    USING target t
    WHERE p.id = t.id AND (t.cover_url IS NULL OR t.cover_url = '')
    RETURNING p.id
),
swapped AS (
    UPDATE item_photos p
    SET image_url = t.cover_url, photo_luminance = t.cover_luminance, photo_luminance_checked_at = t.cover_luminance_checked_at
    FROM target t
    WHERE p.id = t.id AND t.cover_url IS NOT NULL AND t.cover_url <> ''
    RETURNING p.id
)
SELECT t.photo_url::text AS new_cover_url
FROM target t
WHERE EXISTS (SELECT 1 FROM cover);

-- name: SetItemPhotoLuminance :execrows
UPDATE item_photos SET photo_luminance = sqlc.narg(luminance)::real, photo_luminance_checked_at = clock_timestamp()
WHERE id = sqlc.arg(id)::uuid AND image_url = sqlc.arg(image_url);
