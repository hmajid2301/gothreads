-- name: GetUserByOAuthSub :one
SELECT *
FROM users
WHERE oauth_subject = $1;

-- name: GetUserByEmail :one
SELECT *
FROM users
WHERE email = $1;

-- name: UpsertUser :one
INSERT INTO users (email, name, oauth_subject, oauth_provider, is_approved, is_admin)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (oauth_subject) DO UPDATE SET email = $1, name = $2, updated_at = NOW()
RETURNING *;

-- name: ListActiveUserIDs :many
SELECT id
FROM users
WHERE is_approved
ORDER BY id;
