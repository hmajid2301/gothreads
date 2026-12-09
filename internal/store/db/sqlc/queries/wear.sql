-- name: CreateWearEvent :one
-- Inserts one wear event and bumps the cached items.wear_count and wears_since_wash in a single statement.
-- The item is read through RLS, so an item the caller cannot see yields no row.
WITH inserted AS (
    INSERT INTO wear_history (user_id, item_id, worn_on, source, notes)
    SELECT i.user_id, i.id, sqlc.arg(worn_on)::date, sqlc.arg(source)::text, sqlc.narg(notes)::text
    FROM items i
    WHERE i.id = sqlc.arg(item_id)::uuid
    RETURNING id, user_id, item_id, worn_on, source, notes, created_at
), bumped AS (
    UPDATE items i
    SET wear_count = i.wear_count + 1, wears_since_wash = i.wears_since_wash + 1
    FROM users u
    WHERE i.id = (SELECT item_id FROM inserted) AND u.id = i.user_id
    RETURNING i.wear_count, i.wears_since_wash, u.laundry_threshold, i.price_minor, i.currency
)
SELECT inserted.id, inserted.user_id, inserted.item_id, inserted.worn_on, inserted.source, inserted.notes, inserted.created_at,
    bumped.wear_count, bumped.wears_since_wash, bumped.laundry_threshold, bumped.price_minor, bumped.currency
FROM inserted, bumped;

-- name: MarkItemWashed :one
-- Resets the laundry counter. The item is read through RLS, so another user's item yields no row.
UPDATE items i
SET wears_since_wash = 0, updated_at = NOW()
FROM users u
WHERE i.id = sqlc.arg(item_id)::uuid AND u.id = i.user_id
RETURNING i.wears_since_wash, u.laundry_threshold;


-- name: ListOutfitDays :many
SELECT d.worn_on, d.outfit_id, o.name AS outfit_name, d.status
FROM outfit_days d
JOIN outfits o ON o.id = d.outfit_id
WHERE d.worn_on BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
ORDER BY d.worn_on;

-- name: SetOutfitDay :one
-- Assigns the outfit to the day with the given status in a single statement.
-- A worn day logs one calendar wear per outfit item; a planned day logs nothing.
-- The outfit is read through RLS, so another user's outfit yields no row.
-- Re-saving the day's current outfit as worn logs nothing (prev sees the pre-statement snapshot),
-- but confirming a planned outfit as worn does.
WITH prev AS (
    SELECT outfit_id, status FROM outfit_days WHERE worn_on = sqlc.arg(worn_on)::date
), day AS (
    INSERT INTO outfit_days (user_id, worn_on, outfit_id, status)
    SELECT o.user_id, sqlc.arg(worn_on)::date, o.id, sqlc.arg(status)::text
    FROM outfits o
    WHERE o.id = sqlc.arg(outfit_id)::uuid
    ON CONFLICT (user_id, worn_on) DO UPDATE
    SET outfit_id = EXCLUDED.outfit_id, status = EXCLUDED.status, updated_at = NOW()
    RETURNING worn_on, outfit_id, status
), worn AS (
    INSERT INTO wear_history (user_id, item_id, worn_on, source)
    SELECT i.user_id, i.id, day.worn_on, 'calendar'
    FROM day
    JOIN outfit_items oi ON oi.outfit_id = day.outfit_id
    JOIN items i ON i.id = oi.item_id
    WHERE day.status = 'worn'
        AND NOT EXISTS (SELECT 1 FROM prev WHERE prev.outfit_id = day.outfit_id AND prev.status = 'worn')
    RETURNING item_id
), bumped AS (
    -- Data-modifying CTEs always run, even though nothing selects from this one.
    UPDATE items
    SET wear_count = wear_count + 1, wears_since_wash = wears_since_wash + 1
    WHERE id IN (SELECT item_id FROM worn)
)
SELECT day.worn_on, day.outfit_id, o.name AS outfit_name, day.status
FROM day
JOIN outfits o ON o.id = day.outfit_id;

-- name: ConfirmOutfitDay :one
-- Marks a planned day as worn and logs one calendar wear per outfit item in a single statement.
-- Only a planned row matches, so confirming twice (or a worn or empty day) yields no row and logs nothing.
-- outfit_days is read through RLS, so another user's day yields no row.
WITH day AS (
    UPDATE outfit_days
    SET status = 'worn', updated_at = NOW()
    WHERE worn_on = sqlc.arg(worn_on)::date AND status = 'planned'
    RETURNING worn_on, outfit_id, status
), worn AS (
    INSERT INTO wear_history (user_id, item_id, worn_on, source)
    SELECT i.user_id, i.id, day.worn_on, 'calendar'
    FROM day
    JOIN outfit_items oi ON oi.outfit_id = day.outfit_id
    JOIN items i ON i.id = oi.item_id
    RETURNING item_id
), bumped AS (
    -- Data-modifying CTEs always run, even though nothing selects from this one.
    UPDATE items
    SET wear_count = wear_count + 1, wears_since_wash = wears_since_wash + 1
    WHERE id IN (SELECT item_id FROM worn)
)
SELECT day.worn_on, day.outfit_id, o.name AS outfit_name, day.status
FROM day
JOIN outfits o ON o.id = day.outfit_id;

-- name: ClearOutfitDay :exec
DELETE FROM outfit_days
WHERE worn_on = sqlc.arg(worn_on)::date;
