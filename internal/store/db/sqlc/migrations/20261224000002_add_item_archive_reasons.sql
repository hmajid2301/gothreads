-- +goose Up
-- +goose StatementBegin
ALTER TABLE items
  ADD COLUMN archive_destination text CHECK (archive_destination IN ('sold','donated','gave_away','recycled','binned','lost','returned','other')),
  ADD COLUMN archive_why text CHECK (archive_why IN ('worn_out','doesnt_fit','not_my_style','upgraded','damaged','other')),
  ADD COLUMN archive_amount_minor bigint CHECK (archive_amount_minor >= 0),
  ADD COLUMN archive_currency text CHECK (archive_currency ~ '^[A-Z]{3}$'),
  ADD COLUMN left_on date;

UPDATE items SET left_on = archived_at::date WHERE archived_at IS NOT NULL;

ALTER TABLE items
  ADD CONSTRAINT items_archive_amount_pair CHECK ((archive_amount_minor IS NULL) = (archive_currency IS NULL)),
  ADD CONSTRAINT items_archive_amount_destination CHECK (archive_amount_minor IS NULL OR archive_destination IN ('sold','returned')),
  ADD CONSTRAINT items_left_on_archived CHECK ((archived_at IS NULL) = (left_on IS NULL)),
  ADD CONSTRAINT items_archive_details_archived CHECK (archived_at IS NOT NULL OR (archive_destination IS NULL AND archive_why IS NULL AND archive_amount_minor IS NULL));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items
  DROP CONSTRAINT items_archive_details_archived,
  DROP CONSTRAINT items_left_on_archived,
  DROP CONSTRAINT items_archive_amount_destination,
  DROP CONSTRAINT items_archive_amount_pair;

ALTER TABLE items
  DROP COLUMN left_on,
  DROP COLUMN archive_currency,
  DROP COLUMN archive_amount_minor,
  DROP COLUMN archive_why,
  DROP COLUMN archive_destination;
-- +goose StatementEnd
