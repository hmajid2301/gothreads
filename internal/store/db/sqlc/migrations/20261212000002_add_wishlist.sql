-- +goose Up
CREATE TABLE wants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('style', 'product')),
    name text NOT NULL,
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX wants_user_id_idx ON wants (user_id);

CREATE TABLE want_links (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    want_id uuid NOT NULL REFERENCES wants(id) ON DELETE CASCADE,
    url text NOT NULL CHECK (url <> ''),
    price_minor bigint,
    currency text,
    checked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX want_links_want_id_idx ON want_links (want_id);

GRANT SELECT, INSERT, UPDATE, DELETE ON wants, want_links TO gothreads_app_user;
ALTER TABLE wants ENABLE ROW LEVEL SECURITY;
ALTER TABLE wants FORCE ROW LEVEL SECURITY;
CREATE POLICY wants_owner ON wants USING (user_id = app_current_user_id());
ALTER TABLE want_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE want_links FORCE ROW LEVEL SECURITY;
CREATE POLICY want_links_owner ON want_links USING (
    EXISTS (SELECT 1 FROM wants WHERE id = want_id AND user_id = app_current_user_id())
);

-- +goose Down
DROP TABLE want_links;
DROP TABLE wants;
