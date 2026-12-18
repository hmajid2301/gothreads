-- +goose Up
ALTER TABLE want_links ADD COLUMN brand text;
ALTER TABLE want_links ADD CONSTRAINT want_links_want_id_id_key UNIQUE (want_id, id);

CREATE TABLE want_photos (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    want_id uuid NOT NULL REFERENCES wants(id) ON DELETE CASCADE,
    link_id uuid,
    position bigint GENERATED ALWAYS AS IDENTITY,
    data bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 15728640),
    content_type text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    FOREIGN KEY (want_id, link_id) REFERENCES want_links(want_id, id) ON DELETE CASCADE
);
CREATE INDEX want_photos_scope_idx ON want_photos (want_id, link_id, position);
GRANT SELECT, INSERT, DELETE ON want_photos TO gothreads_app_user;
ALTER TABLE want_photos ENABLE ROW LEVEL SECURITY;
ALTER TABLE want_photos FORCE ROW LEVEL SECURITY;
CREATE POLICY want_photo_owner ON want_photos USING (
    EXISTS (SELECT 1 FROM wants w WHERE w.id = want_photos.want_id AND w.user_id = app_current_user_id())
);

-- +goose Down
DROP TABLE want_photos;
ALTER TABLE want_links DROP CONSTRAINT want_links_want_id_id_key, DROP COLUMN brand;
