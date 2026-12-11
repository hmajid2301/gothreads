-- +goose Up
-- +goose StatementBegin
ALTER TABLE share_links ADD COLUMN IF NOT EXISTS outfit_id UUID REFERENCES outfits (id) ON DELETE CASCADE;
ALTER TABLE share_links ADD COLUMN IF NOT EXISTS password_hash BYTEA;

CREATE OR REPLACE FUNCTION app_share_outfit_id() RETURNS uuid AS $$
    SELECT outfit_id
    FROM share_links
    WHERE token_hash = sha256(convert_to(NULLIF(current_setting('app.share_token', true), ''), 'UTF8'))
      AND (expires_at IS NULL OR expires_at > now());
$$ LANGUAGE sql STABLE;

DROP POLICY IF EXISTS outfits_shared ON outfits;
CREATE POLICY outfits_shared ON outfits FOR SELECT
    USING (
        user_id = (SELECT app_share_owner_id())
        AND ((SELECT app_share_outfit_id()) IS NULL OR id = (SELECT app_share_outfit_id()))
    );

DROP POLICY IF EXISTS items_shared ON items;
CREATE POLICY items_shared ON items FOR SELECT
    USING (
        user_id = (SELECT app_share_owner_id())
        AND archived_at IS NULL
        AND (
            (SELECT app_share_outfit_id()) IS NULL
            OR EXISTS (SELECT 1 FROM outfit_items oi WHERE oi.outfit_id = (SELECT app_share_outfit_id()) AND oi.item_id = items.id)
        )
    );
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS items_shared ON items;
CREATE POLICY items_shared ON items FOR SELECT
    USING (user_id = (SELECT app_share_owner_id()) AND archived_at IS NULL);

DROP POLICY IF EXISTS outfits_shared ON outfits;
CREATE POLICY outfits_shared ON outfits FOR SELECT USING (user_id = (SELECT app_share_owner_id()));

DROP FUNCTION IF EXISTS app_share_outfit_id();

ALTER TABLE share_links DROP COLUMN IF EXISTS password_hash;
ALTER TABLE share_links DROP COLUMN IF EXISTS outfit_id;
-- +goose StatementEnd
