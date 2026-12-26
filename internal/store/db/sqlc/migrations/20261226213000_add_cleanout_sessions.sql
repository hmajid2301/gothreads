-- +goose Up
-- +goose StatementBegin
CREATE TABLE cleanout_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    scope JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    applied_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX cleanout_sessions_open_idx ON cleanout_sessions (user_id) WHERE applied_at IS NULL;

CREATE TABLE cleanout_decisions (
    session_id UUID NOT NULL REFERENCES cleanout_sessions (id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    decision TEXT NOT NULL CHECK (decision IN ('keep', 'sell', 'donate', 'repair', 'skip')),
    decided_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, item_id)
);
CREATE INDEX cleanout_decisions_session_decided_idx ON cleanout_decisions (session_id, decided_at DESC);
CREATE INDEX cleanout_decisions_item_idx ON cleanout_decisions (item_id);
CREATE INDEX cleanout_decisions_user_idx ON cleanout_decisions (user_id);

ALTER TABLE cleanout_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE cleanout_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY cleanout_sessions_owner ON cleanout_sessions USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON cleanout_sessions TO gothreads_app_user;

ALTER TABLE cleanout_decisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE cleanout_decisions FORCE ROW LEVEL SECURITY;
CREATE POLICY cleanout_decisions_owner ON cleanout_decisions USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON cleanout_decisions TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS cleanout_decisions;
DROP TABLE IF EXISTS cleanout_sessions;
-- +goose StatementEnd
