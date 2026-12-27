-- name: InsertTasteSignal :exec
INSERT INTO taste_signals (user_id, kind, item_id, outfit_id, weight, context)
SELECT app_current_user_id(), sqlc.arg(kind)::text, sqlc.narg(item_id)::uuid, sqlc.narg(outfit_id)::uuid, sqlc.arg(weight)::smallint, sqlc.arg(context)::jsonb
WHERE (sqlc.narg(item_id)::uuid IS NULL OR EXISTS (SELECT 1 FROM items WHERE id = sqlc.narg(item_id)::uuid))
  AND (sqlc.narg(outfit_id)::uuid IS NULL OR EXISTS (SELECT 1 FROM outfits WHERE id = sqlc.narg(outfit_id)::uuid));


-- name: GetTasteProfile :one
SELECT * FROM taste_profiles WHERE user_id = app_current_user_id();

-- name: GetTastePrompt :one
SELECT
    COALESCE((SELECT summary FROM taste_profiles WHERE user_id = app_current_user_id()), '')::text AS summary,
    COALESCE((SELECT taste_enabled FROM user_settings WHERE user_id = app_current_user_id()), true)::bool AS enabled;

-- name: GetTasteSignalStats :one
SELECT count(*)::int AS signal_count, max(created_at)::timestamptz AS latest_at
FROM taste_signals;

-- name: ListTasteSignalRows :many
SELECT kind, item_id, outfit_id, weight, created_at
FROM taste_signals
ORDER BY created_at, id;

-- name: ListTasteSignalItems :many
SELECT i.id, i.name, COALESCE(i.color_swatch, '')::text AS colour, COALESCE(i.formality, '')::text AS formality
FROM items i
WHERE i.id IN (
    SELECT s.item_id FROM taste_signals s WHERE s.item_id IS NOT NULL
    UNION
    SELECT oi.item_id FROM outfit_items oi JOIN taste_signals s ON s.outfit_id = oi.outfit_id
);

-- name: ListTasteSignalOutfits :many
SELECT o.id, o.name, COALESCE(array_agg(oi.item_id ORDER BY oi.position) FILTER (WHERE oi.item_id IS NOT NULL), '{}')::uuid[] AS item_ids
FROM outfits o
LEFT JOIN outfit_items oi ON oi.outfit_id = o.id
WHERE o.id IN (SELECT s.outfit_id FROM taste_signals s WHERE s.outfit_id IS NOT NULL)
GROUP BY o.id, o.name;

-- name: SaveGeneratedTasteProfile :one
INSERT INTO taste_profiles (user_id, summary, facts, signal_count, generated_at, updated_at)
SELECT app_current_user_id(), sqlc.arg(summary)::text, sqlc.arg(facts)::jsonb, sqlc.arg(signal_count)::int, now(), now()
WHERE EXISTS (SELECT 1 FROM taste_signals WHERE created_at <= sqlc.arg(latest_at)::timestamptz)
ON CONFLICT (user_id) DO UPDATE SET
    summary = CASE WHEN taste_profiles.edited_at IS NULL THEN EXCLUDED.summary ELSE taste_profiles.summary END,
    pending_summary = CASE WHEN taste_profiles.edited_at IS NULL THEN NULL ELSE EXCLUDED.summary END,
    facts = EXCLUDED.facts,
    signal_count = EXCLUDED.signal_count,
    generated_at = EXCLUDED.generated_at,
    updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: SaveTasteSummary :one
INSERT INTO taste_profiles (user_id, summary, edited_at, updated_at)
VALUES (app_current_user_id(), sqlc.arg(summary)::text, now(), now())
ON CONFLICT (user_id) DO UPDATE SET
    summary = EXCLUDED.summary,
    edited_at = EXCLUDED.edited_at,
    updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: AcceptPendingTasteSummary :execrows
UPDATE taste_profiles
SET summary = pending_summary, pending_summary = NULL, edited_at = NULL, updated_at = now()
WHERE user_id = app_current_user_id() AND pending_summary IS NOT NULL;

-- name: DismissPendingTasteSummary :execrows
UPDATE taste_profiles
SET pending_summary = NULL, updated_at = now()
WHERE user_id = app_current_user_id() AND pending_summary IS NOT NULL;

-- name: DeleteTasteProfile :exec
DELETE FROM taste_profiles WHERE user_id = app_current_user_id();

-- name: DeleteTasteSignals :exec
DELETE FROM taste_signals WHERE user_id = app_current_user_id();

-- name: DismissTasteRefreshJobs :exec
UPDATE jobs SET payload = payload || '{"ai_dismissed":true}'::jsonb
WHERE user_id = app_current_user_id() AND kind = sqlc.arg(kind)::text AND NOT (payload ? 'ai_dismissed');
