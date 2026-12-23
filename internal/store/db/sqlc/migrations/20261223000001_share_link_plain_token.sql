-- +goose Up
-- +goose StatementBegin

-- Tokens are now stored in plain text so links can be shown again after
-- creation. Existing links only ever stored a hash, so their URLs are lost:
-- revoke them all and let owners recreate links as needed.
-- RLS is FORCED on share_links, so even the owner's DELETE sees no rows; lift it briefly to actually delete.
ALTER TABLE share_links NO FORCE ROW LEVEL SECURITY;
DELETE FROM share_links;
ALTER TABLE share_links FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS share_links_by_token ON share_links;

ALTER TABLE share_links ADD COLUMN IF NOT EXISTS token TEXT;
ALTER TABLE share_links ALTER COLUMN token SET NOT NULL;
ALTER TABLE share_links ADD CONSTRAINT share_links_token_key UNIQUE (token);
ALTER TABLE share_links DROP COLUMN IF EXISTS token_hash;

CREATE OR REPLACE FUNCTION app_share_owner_id() RETURNS uuid AS $$
    SELECT user_id
    FROM share_links
    WHERE token = NULLIF(current_setting('app.share_token', true), '')
      AND (expires_at IS NULL OR expires_at > now());
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION app_share_outfit_id() RETURNS uuid AS $$
    SELECT outfit_id
    FROM share_links
    WHERE token = NULLIF(current_setting('app.share_token', true), '')
      AND (expires_at IS NULL OR expires_at > now());
$$ LANGUAGE sql STABLE;

CREATE POLICY share_links_by_token ON share_links FOR SELECT
    USING (token = NULLIF(current_setting('app.share_token', true), ''));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE share_links NO FORCE ROW LEVEL SECURITY;
DELETE FROM share_links;
ALTER TABLE share_links FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS share_links_by_token ON share_links;

ALTER TABLE share_links DROP CONSTRAINT IF EXISTS share_links_token_key;
ALTER TABLE share_links DROP COLUMN IF EXISTS token;
ALTER TABLE share_links ADD COLUMN token_hash BYTEA NOT NULL UNIQUE;

CREATE OR REPLACE FUNCTION app_share_owner_id() RETURNS uuid AS $$
    SELECT user_id
    FROM share_links
    WHERE token_hash = sha256(convert_to(NULLIF(current_setting('app.share_token', true), ''), 'UTF8'))
      AND (expires_at IS NULL OR expires_at > now());
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION app_share_outfit_id() RETURNS uuid AS $$
    SELECT outfit_id
    FROM share_links
    WHERE token_hash = sha256(convert_to(NULLIF(current_setting('app.share_token', true), ''), 'UTF8'))
      AND (expires_at IS NULL OR expires_at > now());
$$ LANGUAGE sql STABLE;

CREATE POLICY share_links_by_token ON share_links FOR SELECT
    USING (token_hash = sha256(convert_to(NULLIF(current_setting('app.share_token', true), ''), 'UTF8')));
-- +goose StatementEnd
