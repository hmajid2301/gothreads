-- +goose Up
-- +goose StatementBegin
CREATE INDEX items_search_idx ON items USING GIN ((
    setweight(to_tsvector('english', name), 'A')
    || setweight(to_tsvector('english', coalesce(brand, '')), 'B')
    || setweight(to_tsvector('english', coalesce(description, '')), 'C')
));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS items_search_idx;
-- +goose StatementEnd
