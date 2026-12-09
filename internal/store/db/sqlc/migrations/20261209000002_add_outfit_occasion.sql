-- +goose Up
-- +goose StatementBegin

ALTER TABLE outfits
    ADD COLUMN occasion TEXT CHECK (
        occasion IN ('Casual', 'Business Casual', 'Date Night', 'Formal', 'Athletic', 'Weekend', 'Travel')
    );

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE outfits DROP COLUMN IF EXISTS occasion;
-- +goose StatementEnd
