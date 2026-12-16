-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS occasions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 32),
    archived_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS occasions_user_name_idx ON occasions (user_id, lower(name));

ALTER TABLE occasions ENABLE ROW LEVEL SECURITY;
ALTER TABLE occasions FORCE ROW LEVEL SECURITY;

CREATE POLICY occasions_owner ON occasions USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON occasions TO gothreads_app_user;

CREATE TABLE IF NOT EXISTS outfit_day_occasions (
    user_id UUID NOT NULL,
    worn_on DATE NOT NULL,
    occasion_id UUID NOT NULL REFERENCES occasions (id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, worn_on, occasion_id),
    FOREIGN KEY (user_id, worn_on) REFERENCES outfit_days (user_id, worn_on) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS outfit_day_occasions_occasion_idx ON outfit_day_occasions (occasion_id);

ALTER TABLE outfit_day_occasions ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_occasions FORCE ROW LEVEL SECURITY;

CREATE POLICY outfit_day_occasions_owner ON outfit_day_occasions USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON outfit_day_occasions TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS outfit_day_occasions_owner ON outfit_day_occasions;
DROP TABLE IF EXISTS outfit_day_occasions;
DROP POLICY IF EXISTS occasions_owner ON occasions;
DROP TABLE IF EXISTS occasions;
-- +goose StatementEnd
