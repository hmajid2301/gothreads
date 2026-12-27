-- name: LatestColdWear :one
WITH latest AS (
    SELECT dw.user_id, dw.day, dw.temp_min_c, dw.location_basis
    FROM day_weather dw
    WHERE dw.user_id = sqlc.arg(user_id)
      AND dw.day < sqlc.arg(today)
      AND dw.temp_min_c <= sqlc.arg(target_low_c)
      AND EXISTS (
          SELECT 1
          FROM wear_history w
          JOIN items i ON i.id = w.item_id AND i.user_id = w.user_id
          WHERE w.user_id = dw.user_id AND w.worn_on = dw.day
      )
    ORDER BY dw.day DESC
    LIMIT 1
)
SELECT l.day, l.temp_min_c, l.location_basis, ARRAY(
    SELECT DISTINCT w.item_id
    FROM wear_history w
    JOIN items i ON i.id = w.item_id AND i.user_id = w.user_id
    WHERE w.user_id = l.user_id AND w.worn_on = l.day
)::uuid[] AS item_ids
FROM latest l;
