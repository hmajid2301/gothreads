-- name: ListBodyMeasurements :many
SELECT kind, value, updated_at FROM body_measurements ORDER BY kind;

-- name: UpsertBodyMeasurement :exec
INSERT INTO body_measurements (user_id, kind, value)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, kind) DO UPDATE
SET value = EXCLUDED.value,
    updated_at = now()
WHERE body_measurements.value IS DISTINCT FROM EXCLUDED.value;

-- name: DeleteBodyMeasurement :exec
DELETE FROM body_measurements WHERE kind = $1;

-- name: ListMySizes :many
SELECT id, category, size_system, size_value, brand FROM my_sizes ORDER BY category, size_system, lower(brand);

-- name: UpsertMySize :one
INSERT INTO my_sizes (user_id, category, size_system, size_value, brand)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, category, size_system, lower(brand)) DO UPDATE
SET size_value = EXCLUDED.size_value,
    brand = EXCLUDED.brand
RETURNING id, category, size_system, size_value, brand;

-- name: DeleteMySize :execrows
DELETE FROM my_sizes WHERE id = $1;

-- name: ListOwnedSizes :many
SELECT category,
    coalesce(min(btrim(brand) COLLATE "C"), '')::text AS brand,
    size_system::text AS size_system,
    size_value::text AS size_value,
    count(*)::int AS count,
    (count(*) FILTER (WHERE size_fit = 'small'))::int AS runs_small,
    (count(*) FILTER (WHERE size_fit = 'large'))::int AS runs_large
FROM items
WHERE archived_at IS NULL
  AND NOT is_draft
  AND size_system IS NOT NULL
  AND size_value IS NOT NULL
GROUP BY category, lower(btrim(coalesce(brand, ''))), size_system, size_value
ORDER BY category, lower(btrim(coalesce(brand, ''))), size_system, size_value;
