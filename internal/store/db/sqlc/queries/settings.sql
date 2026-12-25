-- name: GetUserSettings :one
SELECT * FROM user_settings;

-- name: UpsertUserLocation :exec
INSERT INTO user_settings (user_id, location_name, latitude, longitude, location_timezone)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id) DO UPDATE
SET location_name = EXCLUDED.location_name,
    latitude = EXCLUDED.latitude,
    longitude = EXCLUDED.longitude,
    location_timezone = EXCLUDED.location_timezone,
    updated_at = now();

-- name: GetLocationTimezone :one
SELECT location_timezone FROM user_settings;

-- name: FillLocationTimezone :exec
UPDATE user_settings
SET location_timezone = sqlc.arg(timezone), updated_at = now()
WHERE location_timezone IS NULL
  AND latitude = sqlc.arg(latitude)
  AND longitude = sqlc.arg(longitude);

-- name: UpsertBuilderHideAccessories :exec
INSERT INTO user_settings (user_id, builder_hide_accessories)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET builder_hide_accessories = EXCLUDED.builder_hide_accessories,
    updated_at = now();

-- name: ListCategoryLaundryThresholds :many
SELECT category, threshold FROM category_laundry_thresholds ORDER BY category;

-- name: SetCurrentUserLaundryThresholds :one
WITH u AS (
    UPDATE users SET laundry_threshold = sqlc.arg(threshold)::int, updated_at = now()
    WHERE id = app_current_user_id()
    RETURNING id
), removed AS (
    DELETE FROM category_laundry_thresholds c
    USING u
    WHERE c.user_id = u.id AND NOT (c.category = ANY (sqlc.arg(categories)::text[]))
), upserted AS (
    INSERT INTO category_laundry_thresholds (user_id, category, threshold)
    SELECT u.id, (sqlc.arg(categories)::text[])[n], (sqlc.arg(category_thresholds)::int[])[n]
    FROM u, generate_subscripts(sqlc.arg(categories)::text[], 1) AS n
    ON CONFLICT (user_id, category) DO UPDATE SET threshold = EXCLUDED.threshold
)
SELECT count(*) FROM u;

-- name: UpsertUserUnits :exec
INSERT INTO user_settings (user_id, units)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET units = EXCLUDED.units,
    updated_at = now();

-- name: UpsertUserMinFit :exec
INSERT INTO user_settings (user_id, min_fit)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET min_fit = EXCLUDED.min_fit,
    updated_at = now();

-- name: GetHomeSentenceOpen :one
SELECT home_sentence_open FROM user_settings;

-- name: UpsertHomeSentenceOpen :exec
INSERT INTO user_settings (user_id, home_sentence_open)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET home_sentence_open = EXCLUDED.home_sentence_open,
    updated_at = now();
