-- +goose NO TRANSACTION

-- +goose Up
ALTER TYPE job_status ADD VALUE IF NOT EXISTS 'cancelled';

-- +goose Down
UPDATE jobs SET status = 'failed' WHERE status = 'cancelled';
