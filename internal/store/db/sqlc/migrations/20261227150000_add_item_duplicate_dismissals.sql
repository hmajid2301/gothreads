-- +goose Up
-- +goose StatementBegin
CREATE TABLE item_duplicate_dismissals (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    other_item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, item_id, other_item_id),
    CHECK (item_id < other_item_id)
);
CREATE INDEX item_duplicate_dismissals_item_idx ON item_duplicate_dismissals (item_id);
CREATE INDEX item_duplicate_dismissals_other_idx ON item_duplicate_dismissals (other_item_id);

ALTER TABLE item_duplicate_dismissals ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_duplicate_dismissals FORCE ROW LEVEL SECURITY;
CREATE POLICY item_duplicate_dismissals_owner ON item_duplicate_dismissals USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, DELETE ON item_duplicate_dismissals TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS item_duplicate_dismissals;
-- +goose StatementEnd
