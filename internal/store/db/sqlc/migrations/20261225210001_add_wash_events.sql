-- +goose Up
-- +goose StatementBegin
CREATE TABLE wash_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    washed_on date NOT NULL,
    wears_before integer NOT NULL CHECK (wears_before >= 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX wash_events_item_idx ON wash_events (item_id, washed_on);

ALTER TABLE wash_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE wash_events FORCE ROW LEVEL SECURITY;
CREATE POLICY wash_events_owner ON wash_events USING (user_id = app_current_user_id()) WITH CHECK (
    user_id = app_current_user_id()
    AND EXISTS (SELECT 1 FROM items i WHERE i.id = wash_events.item_id AND i.user_id = app_current_user_id())
);
GRANT SELECT, INSERT, UPDATE, DELETE ON wash_events TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS wash_events_owner ON wash_events;
DROP TABLE IF EXISTS wash_events;
-- +goose StatementEnd
