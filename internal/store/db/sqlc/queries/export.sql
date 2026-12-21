-- name: ExportUser :one
SELECT email, name, laundry_threshold FROM users WHERE id = app_current_user_id();

-- name: ExportSettings :many
SELECT location_name, latitude, longitude, builder_hide_accessories, min_fit FROM user_settings;

-- name: ExportUnits :many
SELECT units FROM user_settings;

-- name: ExportItems :many
SELECT * FROM items ORDER BY created_at, id;

-- name: ExportOutfits :many
SELECT o.*, coalesce(array_agg(oi.item_id ORDER BY oi.item_id) FILTER (WHERE oi.item_id IS NOT NULL), '{}')::uuid[] AS item_ids,
    coalesce((SELECT array_agg(t.tag ORDER BY t.tag) FROM outfit_tags t WHERE t.outfit_id = o.id), '{}')::text[] AS tags
FROM outfits o
LEFT JOIN outfit_items oi ON oi.outfit_id = o.id
GROUP BY o.id
ORDER BY o.created_at, o.id;

-- name: ExportWearHistory :many
SELECT item_id, worn_on, source, notes, created_at FROM wear_history ORDER BY worn_on, created_at, id;

-- name: ExportOutfitDays :many
SELECT d.id, d.worn_on, d.outfit_id, d.status, d.photo_url, d.label,
    coalesce((SELECT array_agg(di.item_id ORDER BY di.position, di.item_id) FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id), '{}')::uuid[] AS item_ids,
    coalesce((SELECT array_agg(dox.occasion_id ORDER BY dox.occasion_id) FROM outfit_day_occasions dox WHERE dox.user_id = d.user_id AND dox.entry_id = d.id), '{}')::uuid[] AS occasion_ids
FROM outfit_days d
ORDER BY d.worn_on, d.created_at, d.id;

-- name: ExportItemPhotos :many
SELECT id, item_id, image_url FROM item_photos ORDER BY item_id, created_at, id;

-- name: ExportOutfitPhotos :many
SELECT id, outfit_id, image_url FROM outfit_photos ORDER BY outfit_id, created_at, id;

-- name: ExportFitPhotos :many
SELECT item_id, pose, image_key FROM item_fit_photos
ORDER BY item_id, array_position(ARRAY['front','back','side','arms_up','sitting']::text[], pose);
