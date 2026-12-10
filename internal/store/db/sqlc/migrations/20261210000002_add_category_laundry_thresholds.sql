-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS category_laundry_thresholds (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category TEXT NOT NULL,
    threshold INTEGER NOT NULL CHECK (threshold > 0),
    PRIMARY KEY (user_id, category)
);

ALTER TABLE category_laundry_thresholds ENABLE ROW LEVEL SECURITY;
ALTER TABLE category_laundry_thresholds FORCE ROW LEVEL SECURITY;

CREATE POLICY category_laundry_thresholds_owner ON category_laundry_thresholds USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON category_laundry_thresholds TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS category_laundry_thresholds_owner ON category_laundry_thresholds;
DROP TABLE IF EXISTS category_laundry_thresholds;
-- +goose StatementEnd
