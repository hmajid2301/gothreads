-- +goose Up
ALTER TABLE outfits ADD COLUMN manual_rating smallint CHECK (manual_rating BETWEEN 0 AND 10);

-- +goose Down
ALTER TABLE outfits DROP COLUMN manual_rating;
