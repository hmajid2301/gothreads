-- name: GetDailyPlay :one
SELECT * FROM daily_plays
WHERE game = sqlc.arg(game)::text AND day = sqlc.arg(day)::date;

-- name: InsertDailyPlay :one
INSERT INTO daily_plays (user_id, game, day, state)
VALUES (app_current_user_id(), sqlc.arg(game)::text, sqlc.arg(day)::date, sqlc.arg(state)::jsonb)
ON CONFLICT (user_id, game, day) DO NOTHING
RETURNING *;

-- name: CompleteDailyPlay :one
INSERT INTO daily_plays (user_id, game, day, state, completed_at)
VALUES (app_current_user_id(), sqlc.arg(game)::text, sqlc.arg(day)::date, sqlc.arg(state)::jsonb, now())
ON CONFLICT (user_id, game, day) DO UPDATE
SET state = EXCLUDED.state, completed_at = COALESCE(daily_plays.completed_at, EXCLUDED.completed_at), updated_at = now()
RETURNING *;

-- name: ListDailyPlayCompletedDays :many
SELECT day FROM daily_plays
WHERE game = sqlc.arg(game)::text AND completed_at IS NOT NULL
ORDER BY day DESC;
