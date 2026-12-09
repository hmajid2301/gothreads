-- +goose Up
-- +goose StatementBegin


CREATE POLICY share_links_by_token ON share_links FOR SELECT
    USING (token_hash = sha256(convert_to(NULLIF(current_setting('app.share_token', true), ''), 'UTF8')));

CREATE OR REPLACE FUNCTION app_share_owner_id() RETURNS uuid AS $$
    SELECT user_id
    FROM share_links
    WHERE token_hash = sha256(convert_to(NULLIF(current_setting('app.share_token', true), ''), 'UTF8'))
      AND (expires_at IS NULL OR expires_at > now());
$$ LANGUAGE sql STABLE;

CREATE POLICY items_shared ON items FOR SELECT USING (user_id = (SELECT app_share_owner_id()));
CREATE POLICY outfits_shared ON outfits FOR SELECT USING (user_id = (SELECT app_share_owner_id()));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS outfits_shared ON outfits;
DROP POLICY IF EXISTS items_shared ON items;
DROP FUNCTION IF EXISTS app_share_owner_id();
DROP POLICY IF EXISTS share_links_by_token ON share_links;
-- +goose StatementEnd
