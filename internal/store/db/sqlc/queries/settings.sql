-- name: GetUserSettings :one
SELECT * FROM user_settings;

-- name: UpsertUserLocation :exec
INSERT INTO user_settings (user_id, location_name, latitude, longitude)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id) DO UPDATE
SET location_name = EXCLUDED.location_name,
    latitude = EXCLUDED.latitude,
    longitude = EXCLUDED.longitude,
    updated_at = now();

-- name: SetCurrentUserLaundryThreshold :execrows
UPDATE users SET laundry_threshold = $1, updated_at = now()
WHERE id = app_current_user_id();
