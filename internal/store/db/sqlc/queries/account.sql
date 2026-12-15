-- name: DeleteCurrentUser :one
DELETE FROM users
WHERE id = app_current_user_id()
  AND (
    (email <> '' AND lower(email) = lower(sqlc.arg(confirm)::text))
    OR (email = '' AND sqlc.arg(confirm)::text = 'DELETE')
  )
RETURNING id;

-- name: LockCurrentUserForWrite :one
SELECT id FROM users WHERE id = app_current_user_id() FOR KEY SHARE;

-- name: GetCurrentUserAccount :one
SELECT email, laundry_threshold FROM users WHERE id = app_current_user_id();
