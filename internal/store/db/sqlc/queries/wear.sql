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

