-- +goose Up
-- +goose StatementBegin

CREATE TYPE job_status AS ENUM (
    'pending',
    'queued',
    'processing',
    'completed',
    'failed'
);

CREATE TABLE jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    status job_status NOT NULL DEFAULT 'pending',
    river_job_id BIGINT REFERENCES river_job (id) ON DELETE SET NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    result JSONB,
    error_message TEXT,
    resource_type TEXT,
    resource_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX jobs_user_created_at_idx ON jobs (user_id, created_at DESC);
CREATE INDEX jobs_user_kind_created_at_idx ON jobs (user_id, kind, created_at DESC);
CREATE INDEX jobs_kind_status_idx ON jobs (kind, status);

GRANT SELECT, INSERT, UPDATE, DELETE ON jobs TO gothreads_app_user;

ALTER TABLE jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE jobs FORCE ROW LEVEL SECURITY;

CREATE POLICY jobs_owner ON jobs USING (user_id = app_current_user_id());

-- migrate existing item_uploads rows if table exists
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'item_uploads') THEN
        INSERT INTO jobs (
            id,
            user_id,
            kind,
            label,
            status,
            river_job_id,
            payload,
            result,
            error_message,
            resource_type,
            resource_id,
            created_at,
            updated_at
        )
        SELECT
            iu.id,
            iu.user_id,
            'item.analyze_upload',
            iu.source_filename,
            iu.status::text::job_status,
            iu.river_job_id,
            jsonb_build_object(
                'batch_id', iu.batch_id,
                'source_filename', iu.source_filename,
                'source_image_key', iu.source_image_key,
                'source_content_type', iu.source_content_type
            ),
            CASE WHEN iu.created_item_id IS NULL THEN NULL ELSE jsonb_build_object('created_item_id', iu.created_item_id) END,
            iu.error_message,
            CASE WHEN iu.created_item_id IS NULL THEN NULL ELSE 'item' END,
            iu.created_item_id,
            iu.created_at,
            iu.updated_at
        FROM item_uploads iu;

        DROP POLICY IF EXISTS item_uploads_owner ON item_uploads;
        DROP TABLE IF EXISTS item_uploads;
        DROP TYPE IF EXISTS item_upload_status;
    END IF;
END $$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS jobs_owner ON jobs;
DROP TABLE IF EXISTS jobs;
DROP TYPE IF EXISTS job_status;
-- +goose StatementEnd
