-- name: ClaimIdempotencyKey :execrows
INSERT INTO idempotency_keys (user_id, key)
VALUES (app_current_user_id(), sqlc.arg(key)::uuid)
ON CONFLICT DO NOTHING;

