-- +goose Up
-- +goose StatementBegin

-- One outfit per user per day. Assigning one logs calendar wear events for its items;
-- replacing or clearing the day does not reverse them (wear_history is append-only).
CREATE TABLE IF NOT EXISTS outfit_days (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    worn_on DATE NOT NULL,
    outfit_id UUID NOT NULL REFERENCES outfits (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, worn_on)
);

ALTER TABLE outfit_days ENABLE ROW LEVEL SECURITY;
ALTER TABLE outfit_days FORCE ROW LEVEL SECURITY;

CREATE POLICY outfit_days_owner ON outfit_days USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON outfit_days TO gothreads_app_user;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS outfit_days_owner ON outfit_days;
DROP TABLE IF EXISTS outfit_days;
-- +goose StatementEnd
