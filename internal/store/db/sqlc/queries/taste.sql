-- name: InsertTasteSignal :exec
INSERT INTO taste_signals (user_id, kind, item_id, outfit_id, weight, context)
SELECT app_current_user_id(), sqlc.arg(kind)::text, sqlc.narg(item_id)::uuid, sqlc.narg(outfit_id)::uuid, sqlc.arg(weight)::smallint, sqlc.arg(context)::jsonb
WHERE (sqlc.narg(item_id)::uuid IS NULL OR EXISTS (SELECT 1 FROM items WHERE id = sqlc.narg(item_id)::uuid))
  AND (sqlc.narg(outfit_id)::uuid IS NULL OR EXISTS (SELECT 1 FROM outfits WHERE id = sqlc.narg(outfit_id)::uuid));

