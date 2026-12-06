-- +goose Up
-- +goose StatementBegin

-- Cached derivative of wear_history row count per item; wear_history is the source of truth.
ALTER TABLE items ADD COLUMN IF NOT EXISTS wear_count INTEGER NOT NULL DEFAULT 0;

-- Append-only, item-level wear events. Manual logs and calendar-derived logs share this table.
CREATE TABLE IF NOT EXISTS wear_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    worn_on DATE NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('manual', 'calendar')),
    notes TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS wear_history_item_worn_on_idx ON wear_history (item_id, worn_on DESC);
CREATE INDEX IF NOT EXISTS wear_history_user_worn_on_idx ON wear_history (user_id, worn_on DESC);

ALTER TABLE wear_history ENABLE ROW LEVEL SECURITY;
ALTER TABLE wear_history FORCE ROW LEVEL SECURITY;

CREATE POLICY wear_history_owner ON wear_history USING (user_id = app_current_user_id());

GRANT SELECT, INSERT, UPDATE, DELETE ON wear_history TO gothreads_app_user;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS wear_history_owner ON wear_history;
DROP TABLE IF EXISTS wear_history;
ALTER TABLE items DROP COLUMN IF EXISTS wear_count;
-- +goose StatementEnd
