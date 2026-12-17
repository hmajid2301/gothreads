-- +goose Up
CREATE SEQUENCE want_link_positions;
ALTER TABLE want_links
    ADD COLUMN position bigint,
    ADD COLUMN preview_title text,
    ADD COLUMN has_preview_image boolean NOT NULL DEFAULT false;
ALTER TABLE want_links ALTER COLUMN position SET DEFAULT nextval('want_link_positions');
GRANT USAGE ON SEQUENCE want_link_positions TO gothreads_app_user;

CREATE TABLE want_link_images (
    link_id uuid PRIMARY KEY REFERENCES want_links(id) ON DELETE CASCADE,
    data bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 262144),
    content_type text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png'))
);
GRANT SELECT, INSERT, UPDATE, DELETE ON want_link_images TO gothreads_app_user;
ALTER TABLE want_link_images ENABLE ROW LEVEL SECURITY;
ALTER TABLE want_link_images FORCE ROW LEVEL SECURITY;
CREATE POLICY want_link_image_owner ON want_link_images USING (
    EXISTS (SELECT 1 FROM want_links l JOIN wants w ON w.id = l.want_id
            WHERE l.id = link_id AND w.user_id = app_current_user_id())
);

-- +goose Down
DROP TABLE want_link_images;
ALTER TABLE want_links DROP COLUMN position, DROP COLUMN preview_title, DROP COLUMN has_preview_image;
DROP SEQUENCE want_link_positions;
