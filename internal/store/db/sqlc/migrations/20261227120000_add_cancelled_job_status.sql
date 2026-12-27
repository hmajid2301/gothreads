-- +goose NO TRANSACTION

-- +goose Up
ALTER TYPE job_status ADD VALUE IF NOT EXISTS 'cancelled';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    ALTER TABLE jobs NO FORCE ROW LEVEL SECURITY;
    UPDATE jobs SET status = 'failed', payload = payload || '{"ai_dismissed":true}'::jsonb,
        error_message = 'Cancelled'
    WHERE status = 'cancelled';
    ALTER TABLE jobs FORCE ROW LEVEL SECURITY;
END $$;
-- +goose StatementEnd
