-- +goose Up
-- +goose StatementBegin

CREATE TABLE IF NOT EXISTS outfits (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    description TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS outfit_items (
    outfit_id UUID NOT NULL REFERENCES outfits (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    PRIMARY KEY (outfit_id, item_id)
);

ALTER TABLE outfits ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfits FORCE ROW LEVEL SECURITY;

CREATE POLICY outfits_owner ON outfits USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO gothreads_app_user;
GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO gothreads_app_user;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS outfits_owner ON outfits;
ALTER TABLE outfits DISABLE ROW LEVEL SECURITY;
DROP TABLE IF EXISTS outfit_items;
DROP TABLE IF EXISTS outfits;
-- +goose StatementEnd
