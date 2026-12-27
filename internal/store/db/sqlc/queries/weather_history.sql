-- name: ListActiveUserIDsAfter :many
SELECT id FROM users
WHERE is_approved AND id > sqlc.arg(after)::uuid
ORDER BY id
LIMIT sqlc.arg(page_size)::int;

-- name: GetWeatherHistoryHome :one
SELECT weather_generation, location_name, latitude, longitude, location_timezone FROM user_settings;

-- name: LockWeatherHistoryHome :one
SELECT weather_generation, location_name, latitude, longitude, location_timezone FROM user_settings FOR UPDATE;

-- name: LockUserSettingsForReplace :exec
SELECT 1 FROM user_settings FOR UPDATE;

-- name: FillWeatherHistoryTimezone :execrows
UPDATE user_settings
SET location_timezone = sqlc.arg(timezone), updated_at = now()
WHERE location_timezone IS NULL
  AND weather_generation = sqlc.arg(generation)
  AND latitude = sqlc.arg(latitude)
  AND longitude = sqlc.arg(longitude);

-- name: ListWeatherHistoryTrips :many
SELECT depart_on, return_on, destination, latitude, longitude FROM trips
WHERE user_id = app_current_user_id() AND depart_on <= sqlc.arg(through_day)::date AND return_on >= sqlc.arg(from_day)::date
ORDER BY depart_on, id;

-- name: ShareWeatherHistoryTrips :many
SELECT depart_on, return_on, destination, latitude, longitude FROM trips
WHERE user_id = app_current_user_id() AND depart_on <= sqlc.arg(through_day)::date AND return_on >= sqlc.arg(from_day)::date
ORDER BY depart_on, id
FOR SHARE;

-- name: ListWeatherMissingActivityDays :many
SELECT DISTINCT a.day::date AS day FROM (
    SELECT worn_on AS day FROM wear_history WHERE user_id = app_current_user_id()
    UNION
    SELECT worn_on FROM outfit_days WHERE user_id = app_current_user_id()
) a
WHERE a.day BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(through_day)::date
  AND NOT EXISTS (SELECT 1 FROM day_weather w WHERE w.user_id = app_current_user_id() AND w.day = a.day)
ORDER BY day;

-- name: ListWeatherMissingActivityBuckets :many
SELECT DISTINCT ((a.day - DATE '1940-01-01') / 14)::int AS bucket FROM (
    SELECT worn_on AS day FROM wear_history WHERE user_id = app_current_user_id()
    UNION
    SELECT worn_on FROM outfit_days WHERE user_id = app_current_user_id()
) a
WHERE a.day BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(through_day)::date
  AND NOT EXISTS (SELECT 1 FROM day_weather w WHERE w.user_id = app_current_user_id() AND w.day = a.day)
ORDER BY bucket
LIMIT sqlc.arg(page_size)::int;

-- name: ListWeatherRecordedDays :many
SELECT day FROM day_weather
WHERE user_id = app_current_user_id() AND day BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(through_day)::date
ORDER BY day;

-- name: LockWeatherHistoryBudget :one
SELECT next_slot_at, cooldown_until, budget_day, used_today FROM weather_history_budget WHERE id FOR UPDATE;

-- name: TakeWeatherHistorySlot :exec
UPDATE weather_history_budget
SET next_slot_at = sqlc.arg(next_slot_at), budget_day = sqlc.arg(budget_day), used_today = sqlc.arg(used_today)
WHERE id;

-- name: SetWeatherHistoryCooldown :exec
UPDATE weather_history_budget SET cooldown_until = GREATEST(cooldown_until, sqlc.arg(until)::timestamptz) WHERE id;
