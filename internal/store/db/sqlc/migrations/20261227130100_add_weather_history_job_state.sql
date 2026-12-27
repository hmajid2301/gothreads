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

-- +goose Down
DROP TABLE weather_history_budget;
ALTER TABLE user_settings DROP COLUMN weather_generation;
