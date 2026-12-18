-- +goose Up
ALTER TABLE want_photos DROP CONSTRAINT want_photos_want_id_link_id_fkey,
    ADD CONSTRAINT want_photos_want_id_link_id_fkey FOREIGN KEY (want_id, link_id)
    REFERENCES want_links(want_id, id) ON DELETE CASCADE ON UPDATE CASCADE;

-- +goose Down
ALTER TABLE want_photos DROP CONSTRAINT want_photos_want_id_link_id_fkey,
    ADD CONSTRAINT want_photos_want_id_link_id_fkey FOREIGN KEY (want_id, link_id)
    REFERENCES want_links(want_id, id) ON DELETE CASCADE;
