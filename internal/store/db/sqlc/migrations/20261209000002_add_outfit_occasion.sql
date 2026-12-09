-- +goose Up
-- +goose StatementBegin

-- One optional primary occasion per outfit, from the same list the builder's
-- AI suggestion uses. Existing outfits have none.
ALTER TABLE outfits
    ADD COLUMN occasion TEXT CHECK (
        occasion IN ('Casual', 'Business Casual', 'Date Night', 'Formal', 'Athletic', 'Weekend', 'Travel')
    );

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outfits DROP COLUMN IF EXISTS occasion;
-- +goose StatementEnd
