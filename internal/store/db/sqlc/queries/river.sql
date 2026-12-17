-- name: RiverBacklog :many
SELECT
    queue,
    state::text AS state,
    count(*)::bigint AS jobs,
    GREATEST(COALESCE(EXTRACT(EPOCH FROM now() - min(scheduled_at)), 0), 0)::float8 AS oldest_seconds
FROM river_job
WHERE state IN ('available', 'running', 'retryable', 'scheduled', 'pending')
GROUP BY queue, state
ORDER BY queue, state;
