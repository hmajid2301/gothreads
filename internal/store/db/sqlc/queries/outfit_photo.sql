-- name: CreateOutfitPhoto :one
INSERT INTO outfit_photos (user_id, outfit_id, image_url)
SELECT o.user_id, o.id, @image_url
FROM outfits o
WHERE o.id = @outfit_id
RETURNING id, image_url, created_at;

-- name: ListOutfitPhotos :many
SELECT id, image_url, created_at
FROM outfit_photos
WHERE outfit_id = @outfit_id
ORDER BY created_at DESC, id DESC;

-- name: DeleteOutfitPhoto :one
DELETE FROM outfit_photos
WHERE id = @id AND outfit_id = @outfit_id
RETURNING image_url;

-- name: LatestOutfitPhoto :one
SELECT image_url
FROM outfit_photos
WHERE outfit_id = @outfit_id
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: LatestOutfitPhotos :many
SELECT DISTINCT ON (outfit_id) outfit_id, image_url
FROM outfit_photos
WHERE outfit_id = ANY(@outfit_ids::uuid[])
ORDER BY outfit_id, created_at DESC, id DESC;
