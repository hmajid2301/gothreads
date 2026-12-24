-- name: ListWants :many
SELECT * FROM wants WHERE user_id = app_current_user_id() ORDER BY created_at DESC, id;

-- name: ListWantLinks :many
SELECT l.* FROM want_links l JOIN wants w ON w.id = l.want_id
WHERE w.user_id = app_current_user_id() ORDER BY l.position NULLS FIRST, l.created_at, l.id;

-- name: ListLinksForWant :many
SELECT l.* FROM want_links l JOIN wants w ON w.id = l.want_id
WHERE l.want_id = $1 AND w.user_id = app_current_user_id() ORDER BY l.position NULLS FIRST, l.created_at, l.id;

-- name: CreateWant :one
INSERT INTO wants (user_id, kind, name, notes, brand, category, size_system, size_value, swatch, formality)
VALUES (app_current_user_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: UpdateWant :one
UPDATE wants SET name = $2, notes = $3, brand = $4, category = $5, size_system = $6, size_value = $7, swatch = $8, formality = $9 WHERE id = $1 AND user_id = app_current_user_id() RETURNING kind;

-- name: DeleteWant :execrows
DELETE FROM wants WHERE id = $1 AND user_id = app_current_user_id();

-- name: CreateWantLink :one
INSERT INTO want_links (want_id, url) SELECT w.id, sqlc.arg(url)::text FROM wants w
WHERE w.id = sqlc.arg(want_id) AND w.kind = sqlc.arg(kind) AND w.user_id = app_current_user_id() RETURNING *;

-- name: LockStyleWant :one
SELECT id FROM wants WHERE id = $1 AND kind = 'style' AND user_id = app_current_user_id() FOR UPDATE;

-- name: ReplaceProductWantLink :execrows
UPDATE want_links l SET id = gen_random_uuid(), url = sqlc.arg(url), price_minor = NULL, currency = NULL,
    checked_at = NULL, preview_title = NULL, has_preview_image = false
FROM wants w WHERE l.want_id = sqlc.arg(want_id) AND l.url <> sqlc.arg(url)
AND w.id = l.want_id AND w.user_id = app_current_user_id() AND w.kind = 'product';

-- name: LockProductWantLinkForReplacement :one
SELECT l.id FROM want_links l JOIN wants w ON w.id = l.want_id
WHERE l.want_id = sqlc.arg(want_id) AND l.url <> sqlc.arg(url) AND w.kind = 'product'
AND w.user_id = app_current_user_id() FOR UPDATE OF l;

-- name: DeleteWantLinkImage :exec
DELETE FROM want_link_images WHERE link_id = $1;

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

-- name: SetWantLinkPreview :execrows
UPDATE want_links l SET
    preview_title = COALESCE(sqlc.narg(title)::text, l.preview_title),
    brand = COALESCE(l.brand, sqlc.narg(brand)::text),
    price_minor = COALESCE(sqlc.narg(price_minor)::bigint, l.price_minor),
    currency = COALESCE(sqlc.narg(currency)::text, l.currency),
    checked_at = CASE WHEN sqlc.narg(price_minor)::bigint IS NOT NULL THEN now() ELSE l.checked_at END,
    has_preview_image = l.has_preview_image OR sqlc.arg(has_image)::boolean
FROM wants w WHERE l.id = sqlc.arg(link_id) AND l.want_id = sqlc.arg(want_id) AND l.url = sqlc.arg(url)
AND w.id = l.want_id AND w.user_id = app_current_user_id();

-- name: UpsertWantLinkImage :exec
INSERT INTO want_link_images (link_id, data, content_type) VALUES ($1, $2, $3)
ON CONFLICT (link_id) DO UPDATE SET data = EXCLUDED.data, content_type = EXCLUDED.content_type;

-- name: GetWantLinkImage :one
SELECT i.data, i.content_type FROM want_link_images i JOIN want_links l ON l.id = i.link_id
JOIN wants w ON w.id = l.want_id
WHERE l.id = sqlc.arg(link_id) AND l.want_id = sqlc.arg(want_id) AND w.user_id = app_current_user_id();

-- name: SetWantLinkBrand :execrows
UPDATE want_links l SET brand = sqlc.arg(brand)::text FROM wants w
WHERE l.id = sqlc.arg(link_id) AND l.want_id = sqlc.arg(want_id)
AND w.id = l.want_id AND w.user_id = app_current_user_id();

-- name: AddWantPhoto :one
INSERT INTO want_photos (want_id, link_id, data, content_type)
SELECT w.id, sqlc.narg(link_id)::uuid, sqlc.arg(data)::bytea, sqlc.arg(content_type)::text FROM wants w
WHERE w.id = sqlc.arg(want_id) AND w.user_id = app_current_user_id()
AND (sqlc.narg(link_id)::uuid IS NULL OR EXISTS (SELECT 1 FROM want_links l WHERE l.want_id = w.id AND l.id = sqlc.narg(link_id)::uuid))
RETURNING id;

-- name: ListWantPhotos :many
SELECT id, want_id, link_id FROM want_photos
WHERE sqlc.narg(want_id)::uuid IS NULL OR want_id = sqlc.narg(want_id)::uuid ORDER BY position;

-- name: GetWantPhoto :one
SELECT data, content_type FROM want_photos
WHERE id = sqlc.arg(photo_id) AND want_id = sqlc.arg(want_id) AND link_id IS NOT DISTINCT FROM sqlc.narg(link_id)::uuid;

-- name: RemoveWantPhoto :execrows
DELETE FROM want_photos
WHERE id = sqlc.arg(photo_id) AND want_id = sqlc.arg(want_id) AND link_id IS NOT DISTINCT FROM sqlc.narg(link_id)::uuid;

-- name: GetWant :one
SELECT * FROM wants WHERE id = $1 AND user_id = app_current_user_id();

-- name: SetWantFitLine :execrows
UPDATE wants SET fit_line = $2 WHERE id = $1 AND user_id = app_current_user_id();

-- name: FillWantDetails :execrows
UPDATE wants SET
  name = CASE WHEN name = sqlc.narg(placeholder)::text AND COALESCE(sqlc.narg(name)::text, '') <> '' THEN sqlc.narg(name)::text ELSE name END,
  brand = COALESCE(NULLIF(brand, ''), sqlc.narg(brand)::text),
  category = COALESCE(category, sqlc.narg(category)::text),
  swatch = CASE WHEN swatch = '' THEN COALESCE(sqlc.narg(swatch)::text, '') ELSE swatch END,
  size_system = CASE WHEN size_system IS NULL AND size_value IS NULL AND COALESCE(category, sqlc.narg(category)::text) = sqlc.narg(category)::text THEN sqlc.narg(size_system)::text ELSE size_system END,
  size_value = CASE WHEN size_system IS NULL AND size_value IS NULL AND COALESCE(category, sqlc.narg(category)::text) = sqlc.narg(category)::text THEN sqlc.narg(size_value)::text ELSE size_value END
WHERE id = sqlc.arg(id) AND user_id = app_current_user_id();
