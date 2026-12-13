-- name: CreateTrip :one
INSERT INTO trips (user_id, destination, depart_on, return_on, bag, shoe_cap, prompt)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListTrips :many
SELECT * FROM trips WHERE user_id = $1 ORDER BY depart_on DESC, id;

-- name: GetTrip :one
SELECT * FROM trips WHERE id = $1 AND user_id = $2;

-- name: LockTrip :one
SELECT * FROM trips WHERE id = $1 AND user_id = $2 FOR UPDATE;

-- name: DeleteTrip :execrows
DELETE FROM trips WHERE id = $1 AND user_id = $2;

-- name: UpdateTripSettings :one
UPDATE trips
SET destination = $1, depart_on = $2, return_on = $3, bag = $4,
    shoe_cap = $5, prompt = $6, plan_version = plan_version + 1
WHERE id = $7 AND user_id = $8
RETURNING *;

-- name: TripWouldDropLooks :one
SELECT EXISTS (
    SELECT 1 FROM trip_look_items li
    JOIN items i ON i.id = li.item_id AND i.user_id = sqlc.arg(user_id)
    WHERE li.trip_id = sqlc.arg(trip_id)
      AND li.look_date NOT BETWEEN sqlc.arg(depart_on)::date AND sqlc.arg(return_on)::date
);

-- name: DropTripLooksOutsideDates :exec
DELETE FROM trip_looks
WHERE trip_looks.trip_id = sqlc.arg(trip_id)
  AND look_date NOT BETWEEN sqlc.arg(depart_on)::date AND sqlc.arg(return_on)::date;

-- name: PruneTripItems :exec
DELETE FROM trip_items ti
WHERE ti.trip_id = $1 AND NOT ti.extra AND NOT EXISTS (
    SELECT 1 FROM trip_look_items li WHERE li.trip_id = ti.trip_id AND li.item_id = ti.item_id
);

-- name: ListTripDays :many
SELECT l.trip_id, l.look_date, l.title, array_agg(li.item_id ORDER BY li.item_id)::uuid[] AS item_ids
FROM trip_looks l
JOIN trip_look_items li USING (trip_id, look_date)
JOIN items i ON i.id = li.item_id AND i.user_id = sqlc.arg(user_id)
WHERE l.trip_id = ANY(sqlc.arg(trip_ids)::uuid[])
GROUP BY l.trip_id, l.look_date, l.title
ORDER BY l.trip_id, l.look_date;

-- name: ListTripPieces :many
SELECT sqlc.embed(ti), sqlc.embed(i),
    COALESCE(i.laundry_threshold, c.threshold, u.laundry_threshold)::int AS laundry_threshold
FROM trip_items ti
JOIN items i ON i.id = ti.item_id AND i.user_id = sqlc.arg(user_id)
JOIN users u ON u.id = i.user_id
LEFT JOIN category_laundry_thresholds c ON c.user_id = i.user_id AND c.category = i.category
WHERE ti.trip_id = ANY(sqlc.arg(trip_ids)::uuid[])
  AND (ti.extra OR EXISTS (
      SELECT 1 FROM trip_look_items li WHERE li.trip_id = ti.trip_id AND li.item_id = ti.item_id
  ))
ORDER BY ti.trip_id, i.category, i.name, i.id;
