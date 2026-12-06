-- name: CreateWearEvent :one
-- Inserts one wear event and bumps the cached items.wear_count in a single statement.
-- The item is read through RLS, so an item the caller cannot see yields no row.
WITH inserted AS (
    INSERT INTO wear_history (user_id, item_id, worn_on, source, notes)
    SELECT i.user_id, i.id, sqlc.arg(worn_on)::date, sqlc.arg(source)::text, sqlc.narg(notes)::text
    FROM items i
    WHERE i.id = sqlc.arg(item_id)::uuid
    RETURNING id, user_id, item_id, worn_on, source, notes, created_at
), bumped AS (
    UPDATE items
    SET wear_count = wear_count + 1
    WHERE id = (SELECT item_id FROM inserted)
)
SELECT id, user_id, item_id, worn_on, source, notes, created_at
FROM inserted;

-- name: ListWearEventsForItem :many
SELECT *
FROM wear_history
WHERE item_id = $1
ORDER BY worn_on DESC, created_at DESC;
