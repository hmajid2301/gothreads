-- +goose Up
ALTER TABLE trips
    ADD COLUMN latitude double precision,
    ADD COLUMN longitude double precision,
    ADD CONSTRAINT trips_location_pair CHECK ((latitude IS NULL) = (longitude IS NULL));

-- +goose Down
ALTER TABLE trips
    DROP CONSTRAINT trips_location_pair,
    DROP COLUMN longitude,
    DROP COLUMN latitude;
