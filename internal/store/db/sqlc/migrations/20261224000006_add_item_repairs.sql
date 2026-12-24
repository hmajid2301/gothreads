-- +goose Up
-- +goose StatementBegin
CREATE TABLE item_repairs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('alteration','repair','shoe_repair','cleaning','care','other')),
    description text NOT NULL CHECK (char_length(description) BETWEEN 1 AND 200),
    cost_minor bigint CHECK (cost_minor >= 0),
    currency text CHECK (currency ~ '^[A-Z]{3}$'),
    done_by text CHECK (char_length(done_by) <= 100),
    dropped_on date,
    due_on date,
    done_on date,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT item_repairs_cost_pair CHECK ((cost_minor IS NULL) = (currency IS NULL)),
    CONSTRAINT item_repairs_open_needs_dropped CHECK (done_on IS NOT NULL OR dropped_on IS NOT NULL),
    CONSTRAINT item_repairs_due_after_dropped CHECK (due_on IS NULL OR dropped_on IS NULL OR due_on >= dropped_on),
    CONSTRAINT item_repairs_done_after_dropped CHECK (done_on IS NULL OR dropped_on IS NULL OR done_on >= dropped_on)
);
CREATE INDEX item_repairs_item_idx ON item_repairs (item_id, created_at DESC);
CREATE INDEX item_repairs_open_idx ON item_repairs (user_id, due_on) WHERE done_on IS NULL;

CREATE TABLE item_repair_photos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    repair_id UUID NOT NULL REFERENCES item_repairs (id) ON DELETE CASCADE,
    stage text NOT NULL CHECK (stage IN ('before','after')),
    image_url text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX item_repair_photos_repair_idx ON item_repair_photos (repair_id, created_at);

ALTER TABLE items
  ADD COLUMN at_repair boolean NOT NULL DEFAULT false,
  ADD COLUMN repair_due_on date,
  ADD COLUMN repair_next_due_on date;

ALTER TABLE item_repairs ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_repairs FORCE ROW LEVEL SECURITY;
CREATE POLICY item_repairs_owner ON item_repairs USING (user_id = app_current_user_id()) WITH CHECK (
    user_id = app_current_user_id()
    AND EXISTS (SELECT 1 FROM items i WHERE i.id = item_repairs.item_id AND i.user_id = app_current_user_id())
);
GRANT SELECT, INSERT, UPDATE, DELETE ON item_repairs TO gothreads_app_user;

ALTER TABLE item_repair_photos ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_repair_photos FORCE ROW LEVEL SECURITY;
CREATE POLICY item_repair_photos_owner ON item_repair_photos USING (user_id = app_current_user_id()) WITH CHECK (
    user_id = app_current_user_id()
    AND EXISTS (SELECT 1 FROM item_repairs r WHERE r.id = item_repair_photos.repair_id AND r.user_id = app_current_user_id())
);
GRANT SELECT, INSERT, UPDATE, DELETE ON item_repair_photos TO gothreads_app_user;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION item_repairs_sync_item() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    target uuid := CASE WHEN TG_OP = 'DELETE' THEN OLD.item_id ELSE NEW.item_id END;
BEGIN
    UPDATE items i SET
        at_repair = s.open_count > 0,
        repair_due_on = CASE WHEN s.open_count = 0 OR s.undated > 0 THEN NULL ELSE s.latest_due END,
        repair_next_due_on = s.earliest_due
    FROM (
        SELECT count(*) AS open_count,
               count(*) FILTER (WHERE r.due_on IS NULL) AS undated,
               max(r.due_on) AS latest_due,
               min(r.due_on) AS earliest_due
        FROM item_repairs r
        WHERE r.item_id = target AND r.done_on IS NULL
    ) s
    WHERE i.id = target;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER item_repairs_sync_item
AFTER INSERT OR UPDATE OR DELETE ON item_repairs
FOR EACH ROW EXECUTE FUNCTION item_repairs_sync_item();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS item_repairs_sync_item ON item_repairs;
DROP FUNCTION IF EXISTS item_repairs_sync_item();
ALTER TABLE items
  DROP COLUMN repair_next_due_on,
  DROP COLUMN repair_due_on,
  DROP COLUMN at_repair;
DROP TABLE IF EXISTS item_repair_photos;
DROP TABLE IF EXISTS item_repairs;
-- +goose StatementEnd
