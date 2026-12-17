-- name: ListWants :many
SELECT * FROM wants WHERE user_id = app_current_user_id() ORDER BY created_at DESC, id;

-- name: ListWantLinks :many
SELECT l.* FROM want_links l JOIN wants w ON w.id = l.want_id
WHERE w.user_id = app_current_user_id() ORDER BY l.created_at, l.id;

-- name: ListLinksForWant :many
SELECT l.* FROM want_links l JOIN wants w ON w.id = l.want_id
WHERE l.want_id = $1 AND w.user_id = app_current_user_id() ORDER BY l.created_at, l.id;

-- name: CreateWant :one
INSERT INTO wants (user_id, kind, name, notes, brand, category, size_system, size_value)
VALUES (app_current_user_id(), $1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: UpdateWant :one
UPDATE wants SET name = $2, notes = $3, brand = $4, category = $5, size_system = $6, size_value = $7 WHERE id = $1 AND user_id = app_current_user_id() RETURNING kind;

-- name: DeleteWant :execrows
DELETE FROM wants WHERE id = $1 AND user_id = app_current_user_id();

-- name: CreateWantLink :one
INSERT INTO want_links (want_id, url) SELECT w.id, sqlc.arg(url)::text FROM wants w
WHERE w.id = sqlc.arg(want_id) AND w.kind = sqlc.arg(kind) AND w.user_id = app_current_user_id() RETURNING *;

-- name: ReplaceProductWantLink :execrows
UPDATE want_links SET id = gen_random_uuid(), url = sqlc.arg(url), price_minor = NULL, currency = NULL, checked_at = NULL
WHERE want_id = sqlc.arg(want_id) AND url <> sqlc.arg(url);

-- name: DeleteStyleWantLink :execrows
DELETE FROM want_links l USING wants w
WHERE l.id = sqlc.arg(link_id) AND l.want_id = sqlc.arg(want_id) AND w.id = l.want_id
AND w.kind = 'style' AND w.user_id = app_current_user_id();

-- name: GetWantLink :one
SELECT l.* FROM want_links l JOIN wants w ON w.id = l.want_id
WHERE l.id = sqlc.arg(link_id) AND l.want_id = sqlc.arg(want_id) AND w.user_id = app_current_user_id();

-- name: SetWantLinkPrice :execrows
UPDATE want_links l SET price_minor = $1, currency = $2, checked_at = now() FROM wants w
WHERE l.id = sqlc.arg(link_id) AND l.want_id = sqlc.arg(want_id) AND l.url = sqlc.arg(url)
AND w.id = l.want_id AND w.user_id = app_current_user_id();

-- name: GetWant :one
SELECT * FROM wants WHERE id = $1 AND user_id = app_current_user_id();

-- name: SetWantFitLine :execrows
UPDATE wants SET fit_line = $2 WHERE id = $1 AND user_id = app_current_user_id();

-- name: FillWantDetails :execrows
UPDATE wants SET
  name = CASE WHEN name = sqlc.narg(placeholder)::text AND COALESCE(sqlc.narg(name)::text, '') <> '' THEN sqlc.narg(name)::text ELSE name END,
  brand = COALESCE(NULLIF(brand, ''), sqlc.narg(brand)::text),
  category = COALESCE(category, sqlc.narg(category)::text),
  size_system = CASE WHEN size_system IS NULL AND size_value IS NULL AND COALESCE(category, sqlc.narg(category)::text) = sqlc.narg(category)::text THEN sqlc.narg(size_system)::text ELSE size_system END,
  size_value = CASE WHEN size_system IS NULL AND size_value IS NULL AND COALESCE(category, sqlc.narg(category)::text) = sqlc.narg(category)::text THEN sqlc.narg(size_value)::text ELSE size_value END
WHERE id = sqlc.arg(id) AND user_id = app_current_user_id();
