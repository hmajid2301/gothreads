-- name: GetOpenCleanoutSession :one
SELECT id, scope, started_at FROM cleanout_sessions WHERE applied_at IS NULL;

-- name: CreateCleanoutSession :one
INSERT INTO cleanout_sessions (user_id, scope)
VALUES (app_current_user_id(), sqlc.arg(scope)::jsonb)
ON CONFLICT (user_id) WHERE applied_at IS NULL DO NOTHING
RETURNING id, scope, started_at;

-- name: ListCleanoutDecisions :many
SELECT item_id, decision, decided_at FROM cleanout_decisions WHERE session_id = $1 ORDER BY decided_at DESC, item_id;

-- name: UpsertCleanoutDecision :execrows
INSERT INTO cleanout_decisions (session_id, user_id, item_id, decision)
SELECT s.id, s.user_id, sqlc.arg(item_id)::uuid, sqlc.arg(decision)::text
FROM cleanout_sessions s
WHERE s.id = sqlc.arg(session_id)::uuid
  AND s.applied_at IS NULL
  AND EXISTS (SELECT 1 FROM items i WHERE i.id = sqlc.arg(item_id)::uuid AND i.archived_at IS NULL)
ON CONFLICT (session_id, item_id) DO UPDATE SET decision = EXCLUDED.decision, decided_at = now();

-- name: DeleteLastCleanoutDecision :one
DELETE FROM cleanout_decisions d
WHERE (d.session_id, d.item_id) = (
    SELECT l.session_id, l.item_id
    FROM cleanout_decisions l
    JOIN cleanout_sessions s ON s.id = l.session_id AND s.applied_at IS NULL
    WHERE l.session_id = $1
    ORDER BY l.decided_at DESC, l.item_id DESC
    LIMIT 1
)
RETURNING d.item_id;

-- name: DeleteOpenCleanoutSession :execrows
DELETE FROM cleanout_sessions WHERE id = $1 AND applied_at IS NULL;
