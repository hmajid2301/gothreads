-- +goose Up
CREATE TABLE body_measurements (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('height', 'chest', 'waist', 'hips', 'inside_leg', 'neck', 'shoulder', 'sleeve', 'foot_length', 'foot_width', 'weight')),
    value int NOT NULL CHECK (value > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, kind)
);

CREATE TABLE my_sizes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category text NOT NULL,
    size_system text NOT NULL,
    size_value text NOT NULL,
    brand text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX my_sizes_entry ON my_sizes (user_id, category, size_system, lower(brand));

ALTER TABLE user_settings
    ADD COLUMN units text NOT NULL DEFAULT 'metric' CHECK (units IN ('metric', 'imperial'));

GRANT SELECT, INSERT, UPDATE, DELETE ON body_measurements, my_sizes TO gothreads_app_user;

ALTER TABLE body_measurements ENABLE ROW LEVEL SECURITY;
ALTER TABLE body_measurements FORCE ROW LEVEL SECURITY;
CREATE POLICY body_measurements_owner ON body_measurements USING (user_id = app_current_user_id());

ALTER TABLE my_sizes ENABLE ROW LEVEL SECURITY;
ALTER TABLE my_sizes FORCE ROW LEVEL SECURITY;
CREATE POLICY my_sizes_owner ON my_sizes USING (user_id = app_current_user_id());

-- +goose Down
ALTER TABLE user_settings DROP COLUMN units;
DROP TABLE my_sizes;
DROP TABLE body_measurements;
