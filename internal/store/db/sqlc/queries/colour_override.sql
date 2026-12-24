-- name: ListColourOverrides :many
SELECT swatch_a, swatch_b, verdict, created_at FROM colour_overrides ORDER BY swatch_a, swatch_b;

-- name: UpsertColourOverride :exec
INSERT INTO colour_overrides (user_id, swatch_a, swatch_b, verdict)
VALUES (sqlc.arg(user_id)::uuid, sqlc.arg(swatch_a)::text, sqlc.arg(swatch_b)::text, sqlc.arg(verdict)::text)
ON CONFLICT (user_id, swatch_a, swatch_b) DO UPDATE SET verdict = EXCLUDED.verdict;

-- name: DeleteColourOverride :exec
DELETE FROM colour_overrides WHERE swatch_a = sqlc.arg(swatch_a)::text AND swatch_b = sqlc.arg(swatch_b)::text;

-- name: DeleteColourOverrides :exec
DELETE FROM colour_overrides;
