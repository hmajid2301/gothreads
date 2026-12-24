-- +goose Up
-- +goose StatementBegin
CREATE TABLE collections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 60),
    description TEXT NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
    season TEXT CHECK (season IN ('spring', 'summer', 'autumn', 'winter')),
    target_count INT CHECK (target_count BETWEEN 1 AND 200),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX collections_user_name_idx ON collections (user_id, lower(name));

CREATE TABLE collection_items (
    collection_id UUID NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    added_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (collection_id, item_id)
);
CREATE INDEX collection_items_item_idx ON collection_items (item_id);

ALTER TABLE collections ENABLE ROW LEVEL SECURITY;
ALTER TABLE collections FORCE ROW LEVEL SECURITY;
CREATE POLICY collections_owner ON collections USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON collections TO gothreads_app_user;

ALTER TABLE collection_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE collection_items FORCE ROW LEVEL SECURITY;
CREATE POLICY collection_items_owner ON collection_items USING (user_id = app_current_user_id()) WITH CHECK (
    user_id = app_current_user_id()
    AND EXISTS (SELECT 1 FROM collections c WHERE c.id = collection_items.collection_id AND c.user_id = app_current_user_id())
    AND EXISTS (SELECT 1 FROM items i WHERE i.id = collection_items.item_id AND i.user_id = app_current_user_id())
);
GRANT SELECT, INSERT, UPDATE, DELETE ON collection_items TO gothreads_app_user;

ALTER TABLE share_links ADD COLUMN collection_id UUID REFERENCES collections (id) ON DELETE CASCADE;
ALTER TABLE share_links DROP CONSTRAINT share_links_outfit_required;
ALTER TABLE share_links ADD CONSTRAINT share_links_one_target CHECK (num_nonnulls(outfit_id, collection_id) = 1);

CREATE FUNCTION app_share_collection_id() RETURNS uuid AS $$
    SELECT collection_id
    FROM share_links
    WHERE token = NULLIF(current_setting('app.share_token', true), '')
      AND (expires_at IS NULL OR expires_at > now());
$$ LANGUAGE sql STABLE;

-- items_shared can't reference collection_items directly: the collection_items WITH CHECK reads items,
-- so Postgres would reject the policies as infinitely recursive. plpgsql is never inlined, which hides the cycle.
CREATE FUNCTION app_share_collection_item_ids() RETURNS uuid[] AS $$
BEGIN
    RETURN ARRAY(SELECT ci.item_id FROM collection_items ci WHERE ci.collection_id = app_share_collection_id());
END;
$$ LANGUAGE plpgsql STABLE;

-- A collection link has no outfit scope, so the old "no scope means every outfit" branch would leak them all.
DROP POLICY IF EXISTS outfits_shared ON outfits;
CREATE POLICY outfits_shared ON outfits FOR SELECT
    USING (user_id = (SELECT app_share_owner_id()) AND id = (SELECT app_share_outfit_id()));

DROP POLICY IF EXISTS items_shared ON items;
CREATE POLICY items_shared ON items FOR SELECT
    USING (
        user_id = (SELECT app_share_owner_id())
        AND archived_at IS NULL
        AND (
            EXISTS (SELECT 1 FROM outfit_items oi WHERE oi.outfit_id = (SELECT app_share_outfit_id()) AND oi.item_id = items.id)
            OR (NOT is_draft AND (SELECT app_share_collection_item_ids()) @> ARRAY[id])
        )
    );

CREATE POLICY collections_shared ON collections FOR SELECT
    USING (id = (SELECT app_share_collection_id()) AND user_id = (SELECT app_share_owner_id()));

-- app_share_collection_item_ids() runs under RLS too, so share viewers need to see the link's memberships.
CREATE POLICY collection_items_shared ON collection_items FOR SELECT
    USING (collection_id = (SELECT app_share_collection_id()));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS collection_items_shared ON collection_items;
DROP POLICY IF EXISTS collections_shared ON collections;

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

DROP POLICY IF EXISTS outfits_shared ON outfits;
CREATE POLICY outfits_shared ON outfits FOR SELECT
    USING (
        user_id = (SELECT app_share_owner_id())
        AND ((SELECT app_share_outfit_id()) IS NULL OR id = (SELECT app_share_outfit_id()))
    );

ALTER TABLE share_links NO FORCE ROW LEVEL SECURITY;
DELETE FROM share_links WHERE collection_id IS NOT NULL;
ALTER TABLE share_links FORCE ROW LEVEL SECURITY;

ALTER TABLE share_links DROP CONSTRAINT IF EXISTS share_links_one_target;
ALTER TABLE share_links ADD CONSTRAINT share_links_outfit_required CHECK (outfit_id IS NOT NULL);
ALTER TABLE share_links DROP COLUMN IF EXISTS collection_id;
DROP FUNCTION IF EXISTS app_share_collection_item_ids();
DROP FUNCTION IF EXISTS app_share_collection_id();

DROP TABLE IF EXISTS collection_items;
DROP TABLE IF EXISTS collections;
-- +goose StatementEnd
