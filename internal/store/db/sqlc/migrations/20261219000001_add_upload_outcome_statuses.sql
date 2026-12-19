-- +goose Up
ALTER TYPE job_status ADD VALUE IF NOT EXISTS 'retrying';
ALTER TYPE job_status ADD VALUE IF NOT EXISTS 'needs_help';

-- +goose Down
-- Postgres cannot drop enum values; fold them back into the closest pre-existing status.
UPDATE jobs SET status = 'failed' WHERE status::text IN ('retrying', 'needs_help');
