-- +goose Up
-- +goose StatementBegin
CREATE TABLE insight_states (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    insight_key TEXT NOT NULL CHECK (char_length(insight_key) <= 200),
    rule TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('cleared', 'dismissed', 'snoozed')),
    action TEXT,
    snooze_until DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, insight_key),
    CHECK (rule = split_part(insight_key, ':', 1)),
    CHECK ((state = 'snoozed') = (snooze_until IS NOT NULL))
);
CREATE INDEX insight_states_recent ON insight_states (user_id, updated_at DESC);

ALTER TABLE insight_states ENABLE ROW LEVEL SECURITY;
ALTER TABLE insight_states FORCE ROW LEVEL SECURITY;
CREATE POLICY insight_states_owner ON insight_states USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON insight_states TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS insight_states_owner ON insight_states;
DROP TABLE IF EXISTS insight_states;
-- +goose StatementEnd
