-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
    ADD COLUMN favourite BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN seasons TEXT[] NOT NULL DEFAULT '{}'
        CONSTRAINT items_seasons_valid CHECK (seasons <@ ARRAY['spring', 'summer', 'autumn', 'winter']::text[]);

ALTER TABLE outfits
    ADD COLUMN favourite BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN seasons TEXT[] NOT NULL DEFAULT '{}'
        CONSTRAINT outfits_seasons_valid CHECK (seasons <@ ARRAY['spring', 'summer', 'autumn', 'winter']::text[]);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outfits DROP COLUMN IF EXISTS seasons, DROP COLUMN IF EXISTS favourite;
ALTER TABLE items DROP COLUMN IF EXISTS seasons, DROP COLUMN IF EXISTS favourite;
-- +goose StatementEnd
