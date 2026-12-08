-- +goose Up
-- +goose StatementBegin

-- Per-user preferences. The weather location is geocoded once when saved, so
-- the forecast lookup only needs the stored coordinates.
CREATE TABLE IF NOT EXISTS user_settings (
    user_id UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    location_name TEXT,
    latitude DOUBLE PRECISION,
    longitude DOUBLE PRECISION,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT user_settings_location_complete CHECK (
        (location_name IS NULL AND latitude IS NULL AND longitude IS NULL)
        OR (location_name IS NOT NULL AND latitude IS NOT NULL AND longitude IS NOT NULL)
    )
);

ALTER TABLE user_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_settings FORCE ROW LEVEL SECURITY;

CREATE POLICY user_settings_owner ON user_settings USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON user_settings TO gothreads_app_user;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS user_settings_owner ON user_settings;
DROP TABLE IF EXISTS user_settings;
-- +goose StatementEnd
