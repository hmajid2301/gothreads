-- name: DismissDuplicate :exec
INSERT INTO item_duplicate_dismissals (user_id, item_id, other_item_id)
SELECT a.user_id, LEAST(a.id, b.id), GREATEST(a.id, b.id)
FROM items a
JOIN items b ON b.id = sqlc.arg(other_item_id)::uuid AND b.user_id = a.user_id
WHERE a.id = sqlc.arg(item_id)::uuid AND a.id <> b.id
ON CONFLICT DO NOTHING;

-- name: ListDismissedWith :many
WITH members AS (
    SELECT m.id
    FROM items q
    JOIN items m ON COALESCE(m.group_id, m.id) = COALESCE(q.group_id, q.id)
    WHERE q.id = sqlc.arg(item_id)::uuid
)
SELECT DISTINCT (CASE WHEN d.item_id IN (SELECT id FROM members) THEN d.other_item_id ELSE d.item_id END)::uuid AS other_id
FROM item_duplicate_dismissals d
WHERE d.item_id IN (SELECT id FROM members) OR d.other_item_id IN (SELECT id FROM members);
