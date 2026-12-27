-- name: SetItemFit :execrows
UPDATE items SET
    fit_level = sqlc.narg(level)::smallint,
    fit_set_at = CASE WHEN sqlc.narg(level)::smallint IS NULL THEN NULL ELSE now() END,
    fit_set_by = sqlc.narg(set_by)::text,
    fit_check_id = sqlc.narg(check_id)::uuid
WHERE id = sqlc.arg(item_id)::uuid;

-- name: InsertFitEvent :exec
INSERT INTO item_fit_events (user_id, item_id, level, set_by, check_id)
VALUES (app_current_user_id(), sqlc.arg(item_id)::uuid, sqlc.narg(level)::smallint, sqlc.narg(set_by)::text, sqlc.narg(check_id)::uuid);

-- name: ListFitEvents :many
SELECT level, set_by, check_id, created_at FROM item_fit_events
WHERE item_id = sqlc.arg(item_id)::uuid
ORDER BY created_at DESC, id DESC
LIMIT 20;

-- name: UpsertFitPhoto :one
WITH old AS (
    SELECT p.image_key FROM item_fit_photos p WHERE p.item_id = sqlc.arg(item_id)::uuid AND p.pose = sqlc.arg(pose)::text
)
INSERT INTO item_fit_photos (user_id, item_id, pose, image_key)
SELECT app_current_user_id(), i.id, sqlc.arg(pose)::text, sqlc.arg(image_key)::text
FROM items i WHERE i.id = sqlc.arg(item_id)::uuid
ON CONFLICT (item_id, pose) DO UPDATE SET image_key = excluded.image_key, created_at = now()
RETURNING id, item_id, pose, image_key, created_at, COALESCE((SELECT image_key FROM old), '')::text AS old_key;

-- name: DeleteFitPhoto :one
DELETE FROM item_fit_photos WHERE item_id = sqlc.arg(item_id)::uuid AND pose = sqlc.arg(pose)::text
RETURNING image_key;

-- name: ListFitPhotos :many
SELECT id, item_id, pose, image_key, created_at FROM item_fit_photos
WHERE item_id = sqlc.arg(item_id)::uuid
ORDER BY array_position(ARRAY['front','back','side','arms_up','sitting']::text[], pose);

-- name: ListFitRules :many
SELECT id, category, position, name, rule, guide_id FROM fit_rules
WHERE category = sqlc.arg(category)::text
ORDER BY position, created_at;

-- name: LockFitRules :exec
SELECT pg_advisory_xact_lock(hashtextextended(app_current_user_id()::text || ':fit_rules:' || sqlc.arg(category)::text, 0));

-- name: FitRuleStats :one
SELECT count(*)::int AS n, COALESCE(max(position) + 1, 0)::int AS next_position
FROM fit_rules WHERE category = sqlc.arg(category)::text;

-- name: UpdateFitRule :execrows
UPDATE fit_rules SET name = sqlc.arg(name)::text, rule = sqlc.arg(rule)::text
WHERE id = sqlc.arg(id)::uuid AND category = sqlc.arg(category)::text;

-- name: DeleteFitRule :one
DELETE FROM fit_rules WHERE id = sqlc.arg(id)::uuid AND category = sqlc.arg(category)::text
RETURNING position;

-- name: CloseFitRuleGap :exec
UPDATE fit_rules SET position = position - 1
WHERE category = sqlc.arg(category)::text AND position > sqlc.arg(position)::int;

-- name: GetFitRulePosition :one
SELECT position FROM fit_rules WHERE id = sqlc.arg(id)::uuid AND category = sqlc.arg(category)::text;

-- name: SwapFitRulePositions :exec
UPDATE fit_rules SET position = CASE WHEN position = sqlc.arg(a)::int THEN sqlc.arg(b)::int ELSE sqlc.arg(a)::int END
WHERE category = sqlc.arg(category)::text AND position IN (sqlc.arg(a)::int, sqlc.arg(b)::int);

-- name: InsertFitRule :one
INSERT INTO fit_rules (user_id, category, position, name, rule, guide_id)
VALUES (
    app_current_user_id(), sqlc.arg(category)::text, sqlc.arg(position)::int, sqlc.arg(name)::text, sqlc.arg(rule)::text,
    (SELECT g.id FROM fit_guides g WHERE g.id = sqlc.narg(guide_id)::uuid)
)
RETURNING id, category, position, name, rule, guide_id;

-- name: CreateFitGuide :one
INSERT INTO fit_guides (user_id, category, item_id, kind, url, image_key, title, content)
VALUES (
    app_current_user_id(), sqlc.arg(category)::text,
    (SELECT i.id FROM items i WHERE i.id = sqlc.narg(item_id)::uuid),
    sqlc.arg(kind)::text, sqlc.narg(url)::text, sqlc.narg(image_key)::text, sqlc.arg(title)::text, sqlc.narg(content)::text
)
RETURNING id, category, item_id, kind, url, image_key, title, content, created_at;

-- name: ListFitGuides :many
SELECT id, category, item_id, kind, url, image_key, title, content, created_at FROM fit_guides
WHERE category = sqlc.arg(category)::text
  AND (item_id IS NULL OR item_id = sqlc.narg(item_id)::uuid)
ORDER BY created_at, id;

-- name: GetFitGuide :one
SELECT id, category, item_id, kind, url, image_key, title, content, created_at FROM fit_guides
WHERE id = sqlc.arg(id)::uuid;

-- name: DeleteFitGuide :one
DELETE FROM fit_guides WHERE id = sqlc.arg(id)::uuid
RETURNING id, category, item_id, kind, url, image_key, title, content, created_at;

-- name: CreateFitCheck :one
INSERT INTO item_fit_checks (id, user_id, item_id, job_id, rules)
SELECT COALESCE(sqlc.narg(id)::uuid, gen_random_uuid()), app_current_user_id(), i.id, sqlc.narg(job_id)::uuid, sqlc.arg(rules)::jsonb
FROM items i WHERE i.id = sqlc.arg(item_id)::uuid
RETURNING id, item_id, job_id, status, level, verdict, tip, findings, rules, created_at, finished_at, false::boolean AS dismissed;

-- name: GetFitCheck :one
SELECT f.id, f.item_id, f.job_id, f.status, f.level, f.verdict, f.tip, f.findings, f.rules, f.created_at, f.finished_at,
    COALESCE(j.payload ? 'ai_dismissed', false)::boolean AS dismissed
FROM item_fit_checks f LEFT JOIN jobs j ON j.id = f.job_id
WHERE f.id = sqlc.arg(id)::uuid;

-- name: LatestSavedFitCheck :one
SELECT id, item_id, job_id, status, level, verdict, tip, findings, rules, created_at, finished_at, false::boolean AS dismissed FROM item_fit_checks
WHERE item_id = sqlc.arg(item_id)::uuid AND status = 'saved'
ORDER BY finished_at DESC NULLS LAST, created_at DESC
LIMIT 1;

-- name: LockFitCheckJob :one
SELECT j.status FROM jobs j JOIN item_fit_checks f ON f.job_id = j.id
WHERE f.id = sqlc.arg(check_id)::uuid FOR UPDATE OF j;

-- name: FinishFitCheck :one
UPDATE item_fit_checks SET
    status = sqlc.arg(status)::text,
    level = sqlc.narg(level)::smallint,
    verdict = sqlc.narg(verdict)::text,
    tip = sqlc.narg(tip)::text,
    findings = sqlc.arg(findings)::jsonb,
    finished_at = now()
WHERE id = sqlc.arg(id)::uuid AND status = 'pending'
RETURNING job_id, item_id;

-- name: MarkFitCheck :execrows
UPDATE item_fit_checks SET status = sqlc.arg(to_status)::text
WHERE id = sqlc.arg(id)::uuid AND status = ANY(sqlc.arg(from_status)::text[]);

-- name: SaveFitCheck :execrows
UPDATE item_fit_checks SET status = 'saved', saved_level = sqlc.arg(level)::smallint
WHERE id = sqlc.arg(id)::uuid AND item_id = sqlc.arg(item_id)::uuid AND status = 'done'
  AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.id = item_fit_checks.job_id AND j.payload ? 'ai_dismissed');

-- name: GetFitCheckSave :one
SELECT status, saved_level FROM item_fit_checks
WHERE id = sqlc.arg(id)::uuid AND item_id = sqlc.arg(item_id)::uuid;
