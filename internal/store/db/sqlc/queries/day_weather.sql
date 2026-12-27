-- name: InsertDayWeather :execrows
INSERT INTO day_weather (
    user_id, day, temp_min_c, temp_max_c, precipitation_mm, weather_code,
    latitude, longitude, timezone, location_name, location_basis, source
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (user_id, day) DO NOTHING;

-- name: ListDayWeatherByDays :many
SELECT * FROM day_weather
WHERE user_id = sqlc.arg(user_id) AND day = ANY(sqlc.arg(days)::date[])
ORDER BY day;

-- name: ListDayWeatherInRange :many
SELECT * FROM day_weather
WHERE user_id = sqlc.arg(user_id) AND day BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(through_day)::date
ORDER BY day;
