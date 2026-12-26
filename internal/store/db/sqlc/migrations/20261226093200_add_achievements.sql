-- +goose Up
-- +goose StatementBegin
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

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS achievement_backfills_owner ON achievement_backfills;
DROP TABLE IF EXISTS achievement_backfills;
DROP POLICY IF EXISTS achievements_owner ON achievements;
DROP TABLE IF EXISTS achievements;
-- +goose StatementEnd
