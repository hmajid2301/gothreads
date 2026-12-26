-- +goose Up
-- +goose StatementBegin
CREATE TABLE taste_profiles (
    user_id UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    summary TEXT NOT NULL DEFAULT '' CHECK (char_length(summary) <= 1500),
    pending_summary TEXT CHECK (char_length(pending_summary) <= 1500),
    facts JSONB NOT NULL DEFAULT '{}'::jsonb,
    signal_count INTEGER NOT NULL DEFAULT 0,
    generated_at TIMESTAMPTZ,
    edited_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE taste_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE taste_profiles FORCE ROW LEVEL SECURITY;
CREATE POLICY taste_profiles_owner ON taste_profiles USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON taste_profiles TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS taste_profiles;
-- +goose StatementEnd
