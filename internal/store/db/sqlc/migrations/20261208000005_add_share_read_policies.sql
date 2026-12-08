-- +goose Up
-- +goose StatementBegin

-- A share view runs with app.share_token set and no app.current_user_id, so
-- the *_owner policies match nothing and every write is denied. These
-- SELECT-only policies let it read the link owner's items and outfits while
-- the link is live. Revoking deletes the row, which ends access immediately.

-- A share view may see only the link row matching its own token.
CREATE POLICY share_links_by_token ON share_links FOR SELECT
    USING (token_hash = sha256(convert_to(NULLIF(current_setting('app.share_token', true), ''), 'UTF8')));

-- Owner of the live share link for this session, or NULL.
CREATE OR REPLACE FUNCTION app_share_owner_id() RETURNS uuid AS $$
    SELECT user_id
    FROM share_links
    WHERE token_hash = sha256(convert_to(NULLIF(current_setting('app.share_token', true), ''), 'UTF8'))
      AND (expires_at IS NULL OR expires_at > now());
$$ LANGUAGE sql STABLE;

-- (SELECT ...) makes the planner evaluate the lookup once per query, not per row.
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
