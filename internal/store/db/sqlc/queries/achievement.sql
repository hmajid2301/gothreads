-- name: ListAchievementItems :many
SELECT id, name, category, wear_count, price_minor, currency, color_swatch, archived_at, left_on, archive_destination, archive_amount_minor, archive_currency
FROM items
WHERE NOT is_draft
ORDER BY id;

-- name: ListAchievementEarnedOn :many
SELECT earned_on FROM achievements WHERE kind = $1 ORDER BY earned_on;

-- name: ListAchievementWears :many
SELECT item_id, worn_on FROM wear_history ORDER BY worn_on, created_at, id;

-- name: ListAchievementRepairs :many
SELECT id, item_id, kind, done_on::date AS done_on
FROM item_repairs
WHERE done_on IS NOT NULL
ORDER BY done_on, id;

-- name: ListAchievementTrips :many
SELECT t.id, t.destination, t.depart_on, t.return_on,
    count(ti.item_id) FILTER (WHERE ti.packed OR ti.worn)::int AS packed,
    count(ti.item_id) FILTER (WHERE ti.worn)::int AS worn
FROM trips t
LEFT JOIN trip_items ti ON ti.trip_id = t.id
GROUP BY t.id
ORDER BY t.return_on, t.id;

-- name: ListAchievementWornEntries :many
SELECT d.id, d.outfit_id, d.worn_on, coalesce(d.photo_url, '')::text AS photo_url,
    coalesce(
        nullif(array(SELECT wi.item_id FROM outfit_day_worn_items wi WHERE wi.user_id = d.user_id AND wi.entry_id = d.id ORDER BY wi.position, wi.item_id), '{}'),
        nullif(array(SELECT di.item_id FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id ORDER BY di.position, di.item_id), '{}'),
        array(SELECT oi.item_id FROM outfit_items oi WHERE oi.outfit_id = d.outfit_id ORDER BY oi.position, oi.item_id)
    )::uuid[] AS item_ids
FROM outfit_days d
WHERE d.status = 'worn'
ORDER BY d.worn_on, d.created_at, d.id;

-- name: LockAchievements :exec
SELECT pg_advisory_xact_lock(hashtextextended(app_current_user_id()::text || ':achievements', 0));

-- name: InsertAchievements :execrows
INSERT INTO achievements (user_id, kind, ref_key, item_id, outfit_id, trip_id, payload, earned_on, seen_at)
SELECT app_current_user_id(), a.kind, a.ref_key, a.item_id, a.outfit_id, a.trip_id, a.payload, a.earned_on,
    -- A kind without a backfill row is on its first sweep, so its older awards arrive already seen.
    CASE WHEN a.earned_on < sqlc.arg(seen_before)::date AND NOT EXISTS (SELECT 1 FROM achievement_backfills b WHERE b.kind = a.kind) THEN now() END
FROM jsonb_to_recordset(sqlc.arg(awards)::jsonb) AS a(kind text, ref_key text, item_id uuid, outfit_id uuid, trip_id uuid, payload jsonb, earned_on date)
ON CONFLICT (user_id, kind, ref_key) DO NOTHING;

-- name: MarkAchievementKindsBackfilled :exec
INSERT INTO achievement_backfills (user_id, kind)
SELECT app_current_user_id(), k FROM unnest(sqlc.arg(kinds)::text[]) AS k
ON CONFLICT (user_id, kind) DO NOTHING;

-- name: ListAchievements :many
SELECT * FROM achievements
WHERE earned_on >= sqlc.arg(since)::date AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind)::text)
ORDER BY earned_on DESC, created_at DESC, id;

-- name: ListUnseenAchievements :many
SELECT * FROM achievements
WHERE seen_at IS NULL AND kind = ANY(sqlc.arg(kinds)::text[])
ORDER BY earned_on, created_at, id;

-- name: MarkAchievementsSeen :execrows
UPDATE achievements SET seen_at = now()
WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND seen_at IS NULL;

-- name: CountAchievementsByKind :many
SELECT kind, count(*)::int AS earned FROM achievements GROUP BY kind ORDER BY kind;
