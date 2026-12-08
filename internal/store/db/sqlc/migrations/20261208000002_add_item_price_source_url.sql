-- +goose Up
-- +goose StatementBegin

-- Price in minor units (pence/cents) with its ISO 4217 currency; both or neither.
ALTER TABLE items ADD COLUMN IF NOT EXISTS price_minor BIGINT CHECK (price_minor >= 0);
ALTER TABLE items ADD COLUMN IF NOT EXISTS currency TEXT CHECK (currency ~ '^[A-Z]{3}$');
ALTER TABLE items ADD CONSTRAINT items_price_currency_pair CHECK ((price_minor IS NULL) = (currency IS NULL));

-- Where the item was bought; product-URL scraping fills this later.
ALTER TABLE items ADD COLUMN IF NOT EXISTS source_url TEXT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items DROP CONSTRAINT IF EXISTS items_price_currency_pair;
ALTER TABLE items DROP COLUMN IF EXISTS source_url;
ALTER TABLE items DROP COLUMN IF EXISTS currency;
ALTER TABLE items DROP COLUMN IF EXISTS price_minor;
-- +goose StatementEnd
