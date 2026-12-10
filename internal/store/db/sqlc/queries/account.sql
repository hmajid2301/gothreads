-- name: DeleteCurrentUser :one
DELETE FROM users
WHERE id = app_current_user_id()
  AND (
    (email <> '' AND lower(email) = lower(sqlc.arg(confirm)::text))
    OR (email = '' AND sqlc.arg(confirm)::text = 'DELETE')
  )
RETURNING id;

-- name: GetCurrentUserEmail :one
SELECT email FROM users WHERE id = app_current_user_id();
