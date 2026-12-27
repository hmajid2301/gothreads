-- +goose Up
CREATE TABLE day_weather (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day date NOT NULL CHECK (day >= DATE '1940-01-01'),
    temp_min_c double precision NOT NULL,
    temp_max_c double precision NOT NULL,
    precipitation_mm double precision NOT NULL CHECK (precipitation_mm >= 0 AND precipitation_mm < 'Infinity'::double precision),
    weather_code smallint NOT NULL CHECK (weather_code BETWEEN 0 AND 99),
    latitude double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    timezone text NOT NULL,
    location_name text NOT NULL,
    location_basis text NOT NULL CHECK (location_basis IN ('home_daily', 'home_assumed', 'trip')),
    source text NOT NULL CHECK (source IN ('open_meteo_past_forecast', 'open_meteo_archive')),
    fetched_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, day),
    CHECK (temp_min_c > '-Infinity'::double precision AND temp_max_c < 'Infinity'::double precision AND temp_min_c <= temp_max_c)
);

ALTER TABLE day_weather ENABLE ROW LEVEL SECURITY;
ALTER TABLE day_weather FORCE ROW LEVEL SECURITY;
CREATE POLICY day_weather_owner ON day_weather
    USING (user_id = app_current_user_id()) WITH CHECK (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON day_weather TO gothreads_app_user;

-- +goose Down
DROP TABLE day_weather;
