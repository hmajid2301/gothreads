-- name: ListInsightStates :many
SELECT * FROM insight_states
WHERE state IN ('cleared', 'dismissed') OR snooze_until > sqlc.arg(today)::date
ORDER BY insight_key;

-- name: UpsertInsightState :one
INSERT INTO insight_states (user_id, insight_key, rule, state, action, snooze_until)
VALUES (app_current_user_id(), sqlc.arg(insight_key)::text, sqlc.arg(rule)::text, sqlc.arg(state)::text, sqlc.narg(action)::text, sqlc.narg(snooze_until)::date)
ON CONFLICT (user_id, insight_key) DO UPDATE
SET rule = EXCLUDED.rule, state = EXCLUDED.state, action = EXCLUDED.action, snooze_until = EXCLUDED.snooze_until, updated_at = now()
RETURNING *;

-- name: DeleteInsightState :exec
DELETE FROM insight_states WHERE insight_key = sqlc.arg(insight_key)::text;

-- name: ListInsightStatesSince :many
SELECT * FROM insight_states
WHERE updated_at >= sqlc.arg(since)::timestamptz
ORDER BY updated_at DESC, insight_key;
