-- name: LockItemForPhoto :one
SELECT id FROM items WHERE id = $1 FOR NO KEY UPDATE;

-- name: HasPhotoBackgroundSource :one
SELECT EXISTS (
    SELECT 1 FROM items
    WHERE id = sqlc.arg(item_id)::uuid AND user_id = sqlc.arg(user_id)::uuid
      AND (image_url = sqlc.arg(source_url)::text AND image_luminance IS NULL OR EXISTS (
          SELECT 1 FROM item_photos WHERE item_id = items.id AND image_url = sqlc.arg(source_url)::text AND photo_luminance IS NULL
      ))
);

-- name: HasActivePhotoBackgroundJob :one
SELECT EXISTS (
    SELECT 1 FROM jobs
    WHERE user_id = sqlc.arg(user_id)::uuid AND id <> sqlc.arg(new_job_id)::uuid
      AND kind = 'item.photo' AND payload->>'item_id' = sqlc.arg(item_id)::text
      AND payload->>'existing_photo_url' = sqlc.arg(source_url)::text
      AND status IN ('pending', 'queued', 'processing', 'retrying') AND needs_operator_at IS NULL
);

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
