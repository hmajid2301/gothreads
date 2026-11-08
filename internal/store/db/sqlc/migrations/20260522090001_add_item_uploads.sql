-- +goose Up
-- +goose StatementBegin

CREATE TYPE item_upload_status AS ENUM (
    'pending',
    'queued',
    'processing',
    'completed',
    'failed'
);

CREATE TABLE item_uploads (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    batch_id UUID NOT NULL,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    river_job_id BIGINT REFERENCES river_job (id) ON DELETE SET NULL,
    source_filename TEXT NOT NULL,
    source_image_key TEXT,
    source_content_type TEXT,
    status item_upload_status NOT NULL DEFAULT 'pending',
    error_message TEXT,
    created_item_id UUID REFERENCES items (id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX item_uploads_user_created_at_idx ON item_uploads (user_id, created_at DESC);
CREATE INDEX item_uploads_batch_id_idx ON item_uploads (batch_id);
CREATE INDEX item_uploads_status_idx ON item_uploads (status);

GRANT SELECT, INSERT, UPDATE, DELETE ON item_uploads TO gothreads_app_user;

ALTER TABLE item_uploads ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_uploads FORCE ROW LEVEL SECURITY;

CREATE POLICY item_uploads_owner ON item_uploads USING (user_id = app_current_user_id());

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS item_uploads_owner ON item_uploads;
DROP TABLE IF EXISTS item_uploads;
DROP TYPE IF EXISTS item_upload_status;
-- +goose StatementEnd
