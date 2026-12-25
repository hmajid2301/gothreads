-- +goose Up
-- +goose StatementBegin
CREATE TABLE outfit_day_worn_items (
    user_id UUID NOT NULL,
    entry_id UUID NOT NULL,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, entry_id, item_id),
    FOREIGN KEY (user_id, entry_id) REFERENCES outfit_days (user_id, id) ON DELETE CASCADE
);

CREATE INDEX outfit_day_worn_items_item_idx ON outfit_day_worn_items (item_id);

ALTER TABLE outfit_day_worn_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_worn_items FORCE ROW LEVEL SECURITY;

CREATE POLICY outfit_day_worn_items_owner ON outfit_day_worn_items USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON outfit_day_worn_items TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS outfit_day_worn_items_owner ON outfit_day_worn_items;
DROP TABLE IF EXISTS outfit_day_worn_items;
-- +goose StatementEnd
