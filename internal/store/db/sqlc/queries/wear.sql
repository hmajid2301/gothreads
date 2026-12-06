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
    RETURNING wear_count
)
SELECT inserted.id, inserted.user_id, inserted.item_id, inserted.worn_on, inserted.source, inserted.notes, inserted.created_at, bumped.wear_count
FROM inserted, bumped;

