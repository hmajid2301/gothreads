-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS outfit_day_items (
    user_id UUID NOT NULL,
    worn_on DATE NOT NULL,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, worn_on, item_id),
    FOREIGN KEY (user_id, worn_on) REFERENCES outfit_days (user_id, worn_on) ON DELETE CASCADE
);

ALTER TABLE outfit_day_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfit_day_items FORCE ROW LEVEL SECURITY;

CREATE POLICY outfit_day_items_owner ON outfit_day_items USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON outfit_day_items TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS outfit_day_items_owner ON outfit_day_items;
DROP TABLE IF EXISTS outfit_day_items;
-- +goose StatementEnd
