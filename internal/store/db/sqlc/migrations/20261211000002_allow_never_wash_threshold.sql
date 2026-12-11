-- +goose Up
-- +goose StatementBegin
ALTER TABLE items DROP CONSTRAINT IF EXISTS items_laundry_threshold_check;
ALTER TABLE items ADD CONSTRAINT items_laundry_threshold_check CHECK (laundry_threshold >= 0);

ALTER TABLE category_laundry_thresholds DROP CONSTRAINT IF EXISTS category_laundry_thresholds_threshold_check;
ALTER TABLE category_laundry_thresholds ADD CONSTRAINT category_laundry_thresholds_threshold_check CHECK (threshold >= 0);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
UPDATE items SET laundry_threshold = NULL WHERE laundry_threshold = 0;
DELETE FROM category_laundry_thresholds WHERE threshold = 0;

ALTER TABLE items DROP CONSTRAINT IF EXISTS items_laundry_threshold_check;
ALTER TABLE items ADD CONSTRAINT items_laundry_threshold_check CHECK (laundry_threshold > 0);

ALTER TABLE category_laundry_thresholds DROP CONSTRAINT IF EXISTS category_laundry_thresholds_threshold_check;
ALTER TABLE category_laundry_thresholds ADD CONSTRAINT category_laundry_thresholds_threshold_check CHECK (threshold > 0);
-- +goose StatementEnd
