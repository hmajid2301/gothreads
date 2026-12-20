-- +goose Up
CREATE TABLE trip_day_drafts (
    trip_id uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    day date NOT NULL,
    outfit_id uuid NOT NULL REFERENCES outfits(id) ON DELETE CASCADE,
    PRIMARY KEY (trip_id, day)
);
CREATE INDEX trip_day_drafts_outfit_id_idx ON trip_day_drafts (outfit_id);

GRANT SELECT, INSERT, UPDATE, DELETE ON trip_day_drafts TO gothreads_app_user;

ALTER TABLE trip_day_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE trip_day_drafts FORCE ROW LEVEL SECURITY;
CREATE POLICY trip_day_drafts_owner ON trip_day_drafts USING (
    EXISTS (SELECT 1 FROM trips t WHERE t.id = trip_day_drafts.trip_id AND t.user_id = app_current_user_id())
);

-- +goose Down
DROP TABLE trip_day_drafts;
