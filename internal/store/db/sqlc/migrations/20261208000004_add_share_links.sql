-- +goose Up
-- +goose StatementBegin

-- Public, read-only wardrobe links. Only the sha256 of the token is stored, so
-- the link is shown once at creation. Revoking deletes the row.
CREATE TABLE IF NOT EXISTS share_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE,
    label TEXT,
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS share_links_user_id_idx ON share_links (user_id);

ALTER TABLE share_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE share_links FORCE ROW LEVEL SECURITY;

CREATE POLICY share_links_owner ON share_links USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON share_links TO gothreads_app_user;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS share_links_owner ON share_links;
DROP TABLE IF EXISTS share_links;
-- +goose StatementEnd
