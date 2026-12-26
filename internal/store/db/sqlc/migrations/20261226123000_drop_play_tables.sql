-- +goose Up
-- +goose StatementBegin
DROP TABLE IF EXISTS achievement_backfills;
DROP TABLE IF EXISTS achievements;
DROP TABLE IF EXISTS daily_plays;
-- +goose StatementEnd

-- +goose Down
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

CREATE TABLE achievements (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (char_length(kind) BETWEEN 1 AND 50),
    ref_key TEXT NOT NULL DEFAULT '' CHECK (char_length(ref_key) <= 200),
    item_id UUID REFERENCES items (id) ON DELETE SET NULL,
    outfit_id UUID REFERENCES outfits (id) ON DELETE SET NULL,
    trip_id UUID REFERENCES trips (id) ON DELETE SET NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(payload) = 'object'),
    earned_on DATE NOT NULL,
    seen_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, kind, ref_key)
);
CREATE INDEX achievements_user_earned_idx ON achievements (user_id, earned_on DESC);
CREATE INDEX achievements_item_idx ON achievements (item_id) WHERE item_id IS NOT NULL;
CREATE INDEX achievements_outfit_idx ON achievements (outfit_id) WHERE outfit_id IS NOT NULL;
CREATE INDEX achievements_trip_idx ON achievements (trip_id) WHERE trip_id IS NOT NULL;

ALTER TABLE achievements ENABLE ROW LEVEL SECURITY;
ALTER TABLE achievements FORCE ROW LEVEL SECURITY;
CREATE POLICY achievements_owner ON achievements USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON achievements TO gothreads_app_user;

CREATE TABLE achievement_backfills (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (char_length(kind) BETWEEN 1 AND 50),
    backfilled_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, kind)
);

ALTER TABLE achievement_backfills ENABLE ROW LEVEL SECURITY;
ALTER TABLE achievement_backfills FORCE ROW LEVEL SECURITY;
CREATE POLICY achievement_backfills_owner ON achievement_backfills USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON achievement_backfills TO gothreads_app_user;

-- +goose StatementEnd
