-- +goose Up
ALTER TABLE user_settings ADD COLUMN weather_generation uuid NOT NULL DEFAULT gen_random_uuid();

CREATE TABLE weather_history_budget (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    next_slot_at timestamptz NOT NULL DEFAULT 'epoch',
    cooldown_until timestamptz NOT NULL DEFAULT 'epoch',
    budget_day date NOT NULL DEFAULT DATE '1970-01-01',
    used_today integer NOT NULL DEFAULT 0 CHECK (used_today >= 0)
);
INSERT INTO weather_history_budget DEFAULT VALUES;
GRANT SELECT, UPDATE ON weather_history_budget TO gothreads_app_user;

CREATE TABLE weather_history_slots (
    job_id bigint PRIMARY KEY,
    slot_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON weather_history_slots TO gothreads_app_user;

CREATE TABLE weather_history_archive_attempts (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    bucket_start date NOT NULL,
    selector text NOT NULL,
    attempted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, bucket_start, selector)
);
ALTER TABLE weather_history_archive_attempts ENABLE ROW LEVEL SECURITY;
ALTER TABLE weather_history_archive_attempts FORCE ROW LEVEL SECURITY;
CREATE POLICY weather_history_archive_attempts_owner ON weather_history_archive_attempts
    USING (user_id = app_current_user_id()) WITH CHECK (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON weather_history_archive_attempts TO gothreads_app_user;

-- +goose Down
DROP TABLE weather_history_archive_attempts;
DROP TABLE weather_history_slots;
DROP TABLE weather_history_budget;
ALTER TABLE user_settings DROP COLUMN weather_generation;
