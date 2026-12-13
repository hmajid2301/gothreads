-- +goose Up
CREATE TABLE trips (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    destination text NOT NULL CHECK (destination ~ '[^[:space:]]'),
    depart_on date NOT NULL,
    return_on date NOT NULL,
    bag text NOT NULL CHECK (bag IN ('personal_item', 'carry_on', 'checked')),
    shoe_cap bigint CHECK (shoe_cap > 0),
    prompt text NOT NULL DEFAULT '',
    plan_version bigint NOT NULL DEFAULT 1,
    CHECK (return_on - depart_on BETWEEN 0 AND 13)
);
CREATE INDEX trips_user_id_idx ON trips (user_id);

CREATE TABLE trip_looks (
    trip_id uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    look_date date NOT NULL,
    title text NOT NULL DEFAULT '',
    PRIMARY KEY (trip_id, look_date)
);

CREATE TABLE trip_items (
    trip_id uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    item_id uuid NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    extra boolean NOT NULL DEFAULT false,
    worn boolean NOT NULL DEFAULT false,
    packed boolean NOT NULL DEFAULT false,
    PRIMARY KEY (trip_id, item_id),
    CHECK (NOT (worn AND packed))
);
CREATE INDEX trip_items_item_id_idx ON trip_items (item_id);

CREATE TABLE trip_look_items (
    trip_id uuid NOT NULL,
    look_date date NOT NULL,
    item_id uuid NOT NULL,
    PRIMARY KEY (trip_id, look_date, item_id),
    FOREIGN KEY (trip_id, look_date) REFERENCES trip_looks(trip_id, look_date) ON DELETE CASCADE,
    FOREIGN KEY (trip_id, item_id) REFERENCES trip_items(trip_id, item_id) ON DELETE CASCADE
);
CREATE INDEX trip_look_items_piece_idx ON trip_look_items (trip_id, item_id);

GRANT SELECT, INSERT, UPDATE, DELETE ON trips, trip_looks, trip_items, trip_look_items TO gothreads_app_user;

ALTER TABLE trips ENABLE ROW LEVEL SECURITY;
ALTER TABLE trips FORCE ROW LEVEL SECURITY;
CREATE POLICY trips_owner ON trips USING (user_id = app_current_user_id());

ALTER TABLE trip_looks ENABLE ROW LEVEL SECURITY;
ALTER TABLE trip_looks FORCE ROW LEVEL SECURITY;
CREATE POLICY trip_looks_owner ON trip_looks USING (
    EXISTS (SELECT 1 FROM trips t WHERE t.id = trip_looks.trip_id AND t.user_id = app_current_user_id())
);

ALTER TABLE trip_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE trip_items FORCE ROW LEVEL SECURITY;
CREATE POLICY trip_items_owner ON trip_items USING (
    EXISTS (SELECT 1 FROM trips t WHERE t.id = trip_items.trip_id AND t.user_id = app_current_user_id())
) WITH CHECK (
    EXISTS (SELECT 1 FROM trips t WHERE t.id = trip_items.trip_id AND t.user_id = app_current_user_id())
    AND EXISTS (SELECT 1 FROM items i WHERE i.id = trip_items.item_id AND i.user_id = app_current_user_id())
);

ALTER TABLE trip_look_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE trip_look_items FORCE ROW LEVEL SECURITY;
CREATE POLICY trip_look_items_owner ON trip_look_items USING (
    EXISTS (SELECT 1 FROM trips t WHERE t.id = trip_look_items.trip_id AND t.user_id = app_current_user_id())
);

-- +goose Down
DROP TABLE trip_look_items;
DROP TABLE trip_items;
DROP TABLE trip_looks;
DROP TABLE trips;
