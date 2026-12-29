-- name: CreateWearEvent :one
WITH inserted AS (
    INSERT INTO wear_history (user_id, item_id, worn_on, source, notes)
    SELECT i.user_id, i.id, sqlc.arg(worn_on)::date, sqlc.arg(source)::text, sqlc.narg(notes)::text
    FROM items i
    WHERE i.id = sqlc.arg(item_id)::uuid
    RETURNING id, user_id, item_id, worn_on, source, notes, created_at
), fresh AS (
    SELECT (NOT EXISTS (SELECT 1 FROM wear_history w WHERE w.item_id = sqlc.arg(item_id)::uuid AND w.worn_on = sqlc.arg(worn_on)::date))::int AS n
), bumped AS (
    UPDATE items i
    SET wear_count = i.wear_count + fresh.n, wears_since_wash = i.wears_since_wash + fresh.n
    FROM users u, fresh
    WHERE i.id = (SELECT item_id FROM inserted) AND u.id = i.user_id
    RETURNING i.wear_count, i.wears_since_wash, COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited, i.category, i.materials, i.price_minor, i.currency
)
SELECT inserted.id, inserted.user_id, inserted.item_id, inserted.worn_on, inserted.source, inserted.notes, inserted.created_at,
    bumped.wear_count, bumped.wears_since_wash, bumped.laundry_threshold, bumped.laundry_inherited, bumped.category, bumped.materials, bumped.price_minor, bumped.currency
FROM inserted, bumped;

-- name: ListLastWornDates :many
SELECT item_id, MAX(worn_on)::date AS last_worn
FROM wear_history
GROUP BY item_id;

-- name: ListItemWearEvents :many
SELECT wh.id, wh.user_id, wh.item_id, wh.worn_on, wh.source, wh.notes, wh.created_at, o.name AS outfit_name,
    coalesce((SELECT array_agg(oc.name ORDER BY lower(oc.name)) FROM outfit_day_occasions dox JOIN occasions oc ON oc.id = dox.occasion_id
        WHERE dox.user_id = d.user_id AND dox.entry_id = d.id), '{}')::text[] AS occasions
FROM wear_history wh
LEFT JOIN outfit_days d ON d.user_id = wh.user_id AND d.id = wh.calendar_entry_id
LEFT JOIN outfits o ON o.id = d.outfit_id
WHERE wh.item_id = sqlc.arg(item_id)::uuid
ORDER BY wh.worn_on DESC, wh.created_at DESC;

-- name: ListItemCoWears :many
SELECT DISTINCT o.worn_on, i.id, i.name, i.category, i.image_url, i.group_id, lower(i.name) AS sort_name
FROM wear_history me
JOIN wear_history o ON o.worn_on = me.worn_on AND o.item_id <> me.item_id
JOIN items i ON i.id = o.item_id
WHERE me.item_id = sqlc.arg(item_id)::uuid
ORDER BY o.worn_on DESC, sort_name, i.id;

-- name: ListItemWashEvents :many
SELECT id, washed_on, wears_before
FROM wash_events
WHERE item_id = sqlc.arg(item_id)::uuid
ORDER BY washed_on DESC, created_at DESC;

-- name: GetWearEventDay :one
SELECT worn_on FROM wear_history
WHERE id = sqlc.arg(wear_id)::uuid AND item_id = sqlc.arg(item_id)::uuid;

-- name: DeleteWearEvent :one
WITH deleted AS (
    DELETE FROM wear_history
    WHERE id = sqlc.arg(wear_id)::uuid AND item_id = sqlc.arg(item_id)::uuid
    RETURNING item_id, worn_on, created_at, calendar_entry_id
), washed_since AS (
    SELECT EXISTS (
        SELECT 1 FROM wash_events w, deleted d
        WHERE w.item_id = d.item_id AND (w.washed_on, w.created_at) > (d.worn_on, d.created_at)
    ) AS yes
), last_of_day AS (
    SELECT (count(*) = 1)::int AS n FROM wear_history w, deleted d
    WHERE w.item_id = d.item_id AND w.worn_on = d.worn_on
), dropped AS (
    UPDATE items i
    SET wear_count = GREATEST(i.wear_count - last_of_day.n, 0),
        wears_since_wash = CASE WHEN washed_since.yes THEN i.wears_since_wash ELSE GREATEST(i.wears_since_wash - last_of_day.n, 0) END
    FROM users u, washed_since, last_of_day
    WHERE i.id = (SELECT item_id FROM deleted) AND u.id = i.user_id
    RETURNING i.wear_count, i.wears_since_wash, COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited, i.category, i.materials, i.price_minor, i.currency
)
SELECT dropped.wear_count, dropped.wears_since_wash, dropped.laundry_threshold, dropped.laundry_inherited, dropped.category, dropped.materials, dropped.price_minor, dropped.currency, deleted.calendar_entry_id
FROM dropped, deleted;

-- name: MarkItemWashed :one
WITH prior AS (
    SELECT id, user_id, wears_since_wash FROM items
    WHERE id = sqlc.arg(item_id)::uuid
    FOR NO KEY UPDATE
), logged AS (
    INSERT INTO wash_events (user_id, item_id, washed_on, wears_before)
    SELECT user_id, id, sqlc.arg(washed_on)::date, wears_since_wash FROM prior
), washed AS (
    UPDATE items i
    SET wears_since_wash = 0, in_wash = false, in_wash_since = NULL, updated_at = NOW()
    FROM prior, users u
    WHERE i.id = prior.id AND u.id = i.user_id
    RETURNING i.wears_since_wash, COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited, i.category, i.materials
)
SELECT wears_since_wash, laundry_threshold, laundry_inherited, category, materials FROM washed;


-- name: ListOutfitDays :many
SELECT d.id, d.worn_on, d.outfit_id, o.name AS outfit_name, d.status, d.photo_url, d.label, d.is_main,
    coalesce((SELECT p.image_url FROM outfit_photos p WHERE p.outfit_id = d.outfit_id ORDER BY p.created_at DESC, p.id DESC LIMIT 1), '')::text AS outfit_cover,
    EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id) AS swapped
FROM outfit_days d
JOIN outfits o ON o.id = d.outfit_id
WHERE d.worn_on BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
ORDER BY d.worn_on, d.is_main DESC, d.created_at, d.id;

-- name: ListOutfitDayItems :many
SELECT od.id AS entry_id, i.id, i.name, i.category, i.image_url, i.in_wash, i.at_repair, i.repair_due_on, i.color, i.color_swatch, i.outerwear_type, i.pattern, i.outdoor_layer,
    i.materials, i.wears_since_wash,
    COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited
FROM outfit_days od
JOIN LATERAL (
    SELECT wi.item_id, wi.position FROM outfit_day_worn_items wi
    WHERE wi.user_id = od.user_id AND wi.entry_id = od.id
    UNION ALL
    SELECT di.item_id, di.position FROM outfit_day_items di
    WHERE di.user_id = od.user_id AND di.entry_id = od.id
        AND NOT EXISTS (SELECT 1 FROM outfit_day_worn_items wi WHERE wi.user_id = od.user_id AND wi.entry_id = od.id)
    UNION ALL
    SELECT oi.item_id, oi.position FROM outfit_items oi
    WHERE oi.outfit_id = od.outfit_id
        AND NOT EXISTS (SELECT 1 FROM outfit_day_worn_items wi WHERE wi.user_id = od.user_id AND wi.entry_id = od.id)
        AND NOT EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = od.user_id AND di.entry_id = od.id)
) effective ON true
JOIN items i ON i.id = effective.item_id
JOIN users u ON u.id = i.user_id
WHERE od.worn_on BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
ORDER BY od.id, effective.position ASC, i.id ASC;

-- name: DeleteOutfitDayWornItems :exec
DELETE FROM outfit_day_worn_items WHERE entry_id = sqlc.arg(entry_id)::uuid;

-- name: SnapshotOutfitDayWornItems :exec
INSERT INTO outfit_day_worn_items (user_id, entry_id, item_id, position)
SELECT DISTINCT ON (w.item_id) d.user_id, d.id, w.item_id,
    coalesce(
        (SELECT di.position FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id AND di.item_id = w.item_id),
        (SELECT oi.position FROM outfit_items oi WHERE oi.outfit_id = d.outfit_id AND oi.item_id = w.item_id),
        2147483647
    )::int
FROM outfit_days d
JOIN wear_history w ON w.user_id = d.user_id AND w.calendar_entry_id = d.id
WHERE d.id = sqlc.arg(entry_id)::uuid AND d.status = 'worn'
ORDER BY w.item_id;

-- name: LockCalendarDay :exec
SELECT pg_advisory_xact_lock(hashtextextended(app_current_user_id()::text || ':' || (sqlc.arg(worn_on)::date - DATE '2000-01-01')::text, 0));

-- name: ResolveCalendarEntry :one
SELECT id FROM outfit_days
WHERE worn_on = sqlc.arg(worn_on)::date
    AND (sqlc.narg(entry_id)::uuid IS NULL OR id = sqlc.narg(entry_id)::uuid)
ORDER BY is_main DESC, created_at, id LIMIT 1;

-- name: GetCalendarEntryForOutfit :one
SELECT d.id, d.worn_on, d.outfit_id, o.name AS outfit_name, d.status, d.label,
    EXISTS (SELECT 1 FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id) AS swapped
FROM outfit_days d
JOIN outfits o ON o.id = d.outfit_id
WHERE d.worn_on = sqlc.arg(worn_on)::date AND d.outfit_id = sqlc.arg(outfit_id)::uuid
ORDER BY d.is_main DESC, d.created_at, d.id LIMIT 1;

-- name: SetOutfitDay :one
WITH prev AS (
    SELECT id, outfit_id, status, label FROM outfit_days
    WHERE worn_on = sqlc.arg(worn_on)::date AND NOT sqlc.arg(append_entry)::boolean
        AND (sqlc.narg(entry_id)::uuid IS NULL OR id = sqlc.narg(entry_id)::uuid)
    ORDER BY is_main DESC, created_at, id LIMIT 1
), day AS (
    INSERT INTO outfit_days (id, user_id, worn_on, outfit_id, status, label)
    SELECT coalesce(prev.id, gen_random_uuid()), o.user_id, sqlc.arg(worn_on)::date, o.id,
        CASE WHEN sqlc.narg(entry_id)::uuid IS NULL THEN sqlc.arg(status)::text ELSE prev.status END,
        CASE WHEN sqlc.narg(label)::text IS NULL THEN prev.label ELSE nullif(sqlc.narg(label)::text, '') END
    FROM outfits o LEFT JOIN prev ON true
    WHERE o.id = sqlc.arg(outfit_id)::uuid AND NOT o.is_draft
        AND (sqlc.narg(entry_id)::uuid IS NULL OR prev.id IS NOT NULL)
    ON CONFLICT (id) DO UPDATE
    SET outfit_id = EXCLUDED.outfit_id, status = EXCLUDED.status, label = EXCLUDED.label, updated_at = NOW()
    RETURNING id, worn_on, outfit_id, status, label
), kept AS (
    SELECT EXISTS (SELECT 1 FROM prev, day WHERE prev.outfit_id = day.outfit_id)
        AND EXISTS (SELECT 1 FROM outfit_day_items di, day WHERE di.entry_id = day.id) AS swapped
), unswapped AS (
    DELETE FROM outfit_day_items di
    USING day, kept
    WHERE di.entry_id = day.id AND NOT kept.swapped
), worn AS (
    INSERT INTO wear_history (user_id, item_id, worn_on, source, calendar_entry_id)
    SELECT i.user_id, i.id, day.worn_on, 'calendar', day.id
    FROM day
    CROSS JOIN kept
    JOIN LATERAL (
        SELECT di.item_id FROM outfit_day_items di
        WHERE kept.swapped AND di.entry_id = day.id
        UNION ALL
        SELECT oi.item_id FROM outfit_items oi
        WHERE NOT kept.swapped AND oi.outfit_id = day.outfit_id
    ) effective ON true
    JOIN items i ON i.id = effective.item_id
    WHERE day.status = 'worn'
        AND NOT EXISTS (SELECT 1 FROM prev WHERE prev.outfit_id = day.outfit_id AND prev.status = 'worn')
    RETURNING item_id
), unworn AS (
    DELETE FROM wear_history w
    USING day, prev
    WHERE w.calendar_entry_id = day.id
        AND prev.status = 'worn'
        AND NOT (prev.outfit_id = day.outfit_id AND day.status = 'worn')
    RETURNING w.item_id
), changes AS (
    SELECT item_id, SUM(n)::int AS n
    FROM (SELECT item_id, 1 AS n FROM worn UNION ALL SELECT item_id, -1 FROM unworn) c
    GROUP BY item_id
), delta AS (
    -- An item counts once per day: compare its rows for the day before and after this write.
    SELECT changes.item_id, (before.n + changes.n > 0)::int - (before.n > 0)::int AS n
    FROM changes
    CROSS JOIN LATERAL (
        SELECT count(*)::int AS n FROM wear_history w WHERE w.item_id = changes.item_id AND w.worn_on = sqlc.arg(worn_on)::date
    ) before
), locked AS MATERIALIZED (
    SELECT i.id, delta.n FROM items i JOIN delta ON i.id = delta.item_id
    WHERE delta.n <> 0
    -- Match the UUID lock order of trip draft apply.
    ORDER BY i.id FOR NO KEY UPDATE OF i
), bumped AS (
    UPDATE items i
    SET wear_count = GREATEST(i.wear_count + locked.n, 0), wears_since_wash = GREATEST(i.wears_since_wash + locked.n, 0)
    FROM locked
    WHERE i.id = locked.id
)
SELECT day.id, day.worn_on, day.outfit_id, o.name AS outfit_name, day.status, day.label, COALESCE(kept.swapped, false)::bool AS swapped
FROM day
CROSS JOIN kept
JOIN outfits o ON o.id = day.outfit_id;

-- name: ConfirmOutfitDay :one
WITH day AS (
    UPDATE outfit_days
    SET status = 'worn', logged_from_plan = true, updated_at = NOW()
    WHERE id = sqlc.arg(entry_id)::uuid AND status = 'planned'
    RETURNING id, worn_on, outfit_id, status, label
), kept AS (
    SELECT EXISTS (SELECT 1 FROM outfit_day_items di, day WHERE di.entry_id = day.id) AS swapped
), worn AS (
    INSERT INTO wear_history (user_id, item_id, worn_on, source, calendar_entry_id)
    SELECT i.user_id, i.id, day.worn_on, 'calendar', day.id
    FROM day
    CROSS JOIN kept
    JOIN LATERAL (
        SELECT di.item_id FROM outfit_day_items di
        WHERE kept.swapped AND di.entry_id = day.id
        UNION ALL
        SELECT oi.item_id FROM outfit_items oi
        WHERE NOT kept.swapped AND oi.outfit_id = day.outfit_id
    ) effective ON true
    JOIN items i ON i.id = effective.item_id
    -- Acquire the counter-update locks in the same UUID order as trip draft apply.
    ORDER BY i.id FOR NO KEY UPDATE OF i
    RETURNING item_id
), bumped AS (
    UPDATE items
    SET wear_count = wear_count + 1, wears_since_wash = wears_since_wash + 1
    WHERE id IN (SELECT item_id FROM worn)
        AND NOT EXISTS (SELECT 1 FROM wear_history w, day WHERE w.item_id = items.id AND w.worn_on = day.worn_on)
)
SELECT day.id, day.worn_on, day.outfit_id, o.name AS outfit_name, day.status, day.label, COALESCE(kept.swapped, false)::bool AS swapped
FROM day
CROSS JOIN kept
JOIN outfits o ON o.id = day.outfit_id;

-- name: ClearOutfitDay :exec
WITH unworn AS (
    DELETE FROM wear_history WHERE calendar_entry_id = sqlc.arg(entry_id)::uuid
    RETURNING item_id, worn_on
), removed AS (
    DELETE FROM outfit_days WHERE id = sqlc.arg(entry_id)::uuid AND (SELECT count(*) FROM unworn) >= 0
), delta AS (
    SELECT u.item_id, 1 AS n FROM unworn u GROUP BY u.item_id, u.worn_on
    HAVING count(*) = (SELECT count(*) FROM wear_history w WHERE w.item_id = u.item_id AND w.worn_on = u.worn_on)
), locked AS MATERIALIZED (
    SELECT i.id, delta.n FROM items i JOIN delta ON i.id = delta.item_id
    ORDER BY i.id FOR NO KEY UPDATE OF i
)
UPDATE items i
SET wear_count = GREATEST(i.wear_count - locked.n, 0), wears_since_wash = GREATEST(i.wears_since_wash - locked.n, 0)
FROM locked
WHERE i.id = locked.id;

-- name: ClearCalendarDayMain :exec
UPDATE outfit_days SET is_main = false, updated_at = NOW()
WHERE worn_on = sqlc.arg(worn_on)::date AND is_main;

-- name: SetCalendarEntryMain :exec
UPDATE outfit_days SET is_main = true, updated_at = NOW()
WHERE id = sqlc.arg(entry_id)::uuid;

-- name: GetOutfitDayLogState :one
SELECT status, logged_from_plan FROM outfit_days
WHERE id = sqlc.arg(entry_id)::uuid
FOR UPDATE;

-- name: RevertOutfitDayToPlanned :exec
WITH day AS (
    UPDATE outfit_days
    SET status = 'planned', logged_from_plan = false, updated_at = NOW()
    WHERE id = sqlc.arg(entry_id)::uuid AND status = 'worn'
    RETURNING id
), unworn AS (
    DELETE FROM wear_history w USING day WHERE w.calendar_entry_id = day.id
    RETURNING w.item_id, w.worn_on
), unsnapshot AS (
    DELETE FROM outfit_day_worn_items wi USING day WHERE wi.entry_id = day.id
), delta AS (
    SELECT u.item_id, 1 AS n FROM unworn u GROUP BY u.item_id, u.worn_on
    HAVING count(*) = (SELECT count(*) FROM wear_history w WHERE w.item_id = u.item_id AND w.worn_on = u.worn_on)
), locked AS MATERIALIZED (
    SELECT i.id, delta.n FROM items i JOIN delta ON i.id = delta.item_id
    ORDER BY i.id FOR NO KEY UPDATE OF i
)
UPDATE items i
SET wear_count = GREATEST(i.wear_count - locked.n, 0), wears_since_wash = GREATEST(i.wears_since_wash - locked.n, 0)
FROM locked
WHERE i.id = locked.id;

-- name: SetOutfitDayPhoto :one
UPDATE outfit_days
SET photo_url = sqlc.arg(photo_url)::text, updated_at = NOW()
WHERE id = sqlc.arg(entry_id)::uuid
RETURNING worn_on, outfit_id, status, photo_url;

-- name: ClearOutfitDayPhoto :exec
UPDATE outfit_days
SET photo_url = NULL, updated_at = NOW()
WHERE id = sqlc.arg(entry_id)::uuid;

-- name: SetOutfitDayItems :one
WITH req AS (
    SELECT t.item_id, min(t.ord)::int AS position
    FROM unnest(sqlc.arg(item_ids)::uuid[]) WITH ORDINALITY AS t(item_id, ord)
    GROUP BY t.item_id
), day AS (
    SELECT d.id, d.user_id, d.worn_on, d.outfit_id, d.status, d.label
    FROM outfit_days d
    WHERE d.id = sqlc.arg(entry_id)::uuid
        AND (SELECT count(*) FROM items i WHERE i.id IN (SELECT item_id FROM req)) = (SELECT count(*) FROM req)
), outfit_set AS (
    SELECT oi.item_id, oi.position FROM day JOIN outfit_items oi ON oi.outfit_id = day.outfit_id
), target AS (
    SELECT item_id, position FROM req
    UNION ALL
    SELECT item_id, position FROM outfit_set WHERE NOT EXISTS (SELECT 1 FROM req)
), same AS (
    SELECT NOT EXISTS (
        (SELECT item_id FROM target EXCEPT SELECT item_id FROM outfit_set)
        UNION ALL
        (SELECT item_id FROM outfit_set EXCEPT SELECT item_id FROM target)
    ) AS as_outfit
), cleared AS (
    DELETE FROM outfit_day_items di
    USING day, same
    WHERE di.entry_id = day.id AND (same.as_outfit OR di.item_id NOT IN (SELECT item_id FROM target))
), saved AS (
    INSERT INTO outfit_day_items (user_id, entry_id, item_id, position)
    SELECT day.user_id, day.id, target.item_id, target.position
    FROM day, same, target
    WHERE NOT same.as_outfit
    ON CONFLICT (user_id, entry_id, item_id) DO UPDATE SET position = EXCLUDED.position
), unworn AS (
    DELETE FROM wear_history w
    USING day
    WHERE day.status = 'worn' AND w.calendar_entry_id = day.id
        AND w.item_id NOT IN (SELECT item_id FROM target)
    RETURNING w.item_id
), worn AS (
    INSERT INTO wear_history (user_id, item_id, worn_on, source, calendar_entry_id)
    SELECT day.user_id, target.item_id, day.worn_on, 'calendar', day.id
    FROM day, target
    WHERE day.status = 'worn'
        AND NOT EXISTS (SELECT 1 FROM wear_history w WHERE w.calendar_entry_id = day.id AND w.item_id = target.item_id)
    RETURNING item_id
), changes AS (
    SELECT item_id, SUM(n)::int AS n
    FROM (SELECT item_id, 1 AS n FROM worn UNION ALL SELECT item_id, -1 FROM unworn) c
    GROUP BY item_id
), delta AS (
    SELECT changes.item_id, (before.n + changes.n > 0)::int - (before.n > 0)::int AS n
    FROM changes
    CROSS JOIN LATERAL (
        SELECT count(*)::int AS n FROM wear_history w, day WHERE w.item_id = changes.item_id AND w.worn_on = day.worn_on
    ) before
), locked AS MATERIALIZED (
    SELECT i.id, delta.n FROM items i JOIN delta ON i.id = delta.item_id
    WHERE delta.n <> 0
    ORDER BY i.id FOR NO KEY UPDATE OF i
), bumped AS (
    UPDATE items i
    SET wear_count = GREATEST(i.wear_count + locked.n, 0), wears_since_wash = GREATEST(i.wears_since_wash + locked.n, 0)
    FROM locked
    WHERE i.id = locked.id
)
SELECT day.id, day.worn_on, day.outfit_id, o.name AS outfit_name, day.status, day.label, COALESCE(NOT same.as_outfit, false)::bool AS swapped
FROM day
CROSS JOIN same
JOIN outfits o ON o.id = day.outfit_id;

-- name: ListItemWearsSince :many
SELECT item_id, worn_on
FROM wear_history
WHERE worn_on >= sqlc.arg(from_day)::date
ORDER BY worn_on, item_id;

-- name: ListOutfitWearsSince :many
SELECT outfit_id, worn_on
FROM outfit_days
WHERE status = 'worn' AND worn_on >= sqlc.arg(from_day)::date
ORDER BY worn_on;
