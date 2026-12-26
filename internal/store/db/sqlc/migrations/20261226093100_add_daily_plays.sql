-- +goose Up
-- +goose StatementBegin
CREATE TABLE daily_plays (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    game TEXT NOT NULL CHECK (game IN ('pull', 'closetle', 'on_this_day')),
    day DATE NOT NULL,
    state JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(state) = 'object'),
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, game, day)
);

ALTER TABLE daily_plays ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_plays FORCE ROW LEVEL SECURITY;
CREATE POLICY daily_plays_owner ON daily_plays USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON daily_plays TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS daily_plays_owner ON daily_plays;
DROP TABLE IF EXISTS daily_plays;
-- +goose StatementEnd
