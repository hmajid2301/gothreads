-- +goose Up
-- +goose StatementBegin
-- River migrations 7 (notification outbox, SQL cleanup) and 8 (no-op on Postgres),
-- copied from riverpgxv5 v0.51.2 migration/main. Seed river_migration so
-- River's migrator sees the schema as current.

CREATE TABLE river_notification (
    id bigserial PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    payload text NOT NULL,
    topic text NOT NULL,
    CONSTRAINT topic_length CHECK (length(topic) > 0 AND length(topic) < 128)
);

CREATE INDEX river_notification_created_at_idx ON river_notification (created_at);
CREATE INDEX river_notification_topic_id_idx ON river_notification (topic, id);

GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE river_notification TO gothreads_app_user;
GRANT USAGE, SELECT ON SEQUENCE river_notification_id_seq TO gothreads_app_user;

DROP TABLE river_client_queue;
DROP TABLE river_client;

ALTER TABLE river_job ALTER COLUMN max_attempts SET DEFAULT 25;
ALTER TABLE river_queue ALTER COLUMN updated_at SET DEFAULT CURRENT_TIMESTAMP;

INSERT INTO river_migration (line, version)
VALUES
  ('main', 7),
  ('main', 8);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM river_migration WHERE line = 'main' AND version IN (7, 8);

ALTER TABLE river_queue ALTER COLUMN updated_at DROP DEFAULT;
ALTER TABLE river_job ALTER COLUMN max_attempts DROP DEFAULT;

CREATE UNLOGGED TABLE river_client (
    id text PRIMARY KEY NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    metadata jsonb NOT NULL DEFAULT '{}',
    paused_at timestamptz,
    updated_at timestamptz NOT NULL,
    CONSTRAINT name_length CHECK (char_length(id) > 0 AND char_length(id) < 128)
);

CREATE UNLOGGED TABLE river_client_queue (
    river_client_id text NOT NULL REFERENCES river_client (id) ON DELETE CASCADE,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    max_workers bigint NOT NULL DEFAULT 0,
    metadata jsonb NOT NULL DEFAULT '{}',
    num_jobs_completed bigint NOT NULL DEFAULT 0,
    num_jobs_running bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (river_client_id, name),
    CONSTRAINT name_length CHECK (char_length(name) > 0 AND char_length(name) < 128),
    CONSTRAINT num_jobs_completed_zero_or_positive CHECK (num_jobs_completed >= 0),
    CONSTRAINT num_jobs_running_zero_or_positive CHECK (num_jobs_running >= 0)
);

GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE river_client TO gothreads_app_user;
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE river_client_queue TO gothreads_app_user;

REVOKE USAGE, SELECT ON SEQUENCE river_notification_id_seq FROM gothreads_app_user;
REVOKE SELECT, INSERT, UPDATE, DELETE ON TABLE river_notification FROM gothreads_app_user;
DROP TABLE river_notification;
-- +goose StatementEnd
