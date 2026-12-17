-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS fit_guides (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category TEXT NOT NULL,
    item_id UUID REFERENCES items (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('link', 'photo')),
    url TEXT,
    image_key TEXT,
    title TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    content TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fit_guides_source CHECK (
        (kind = 'link' AND url IS NOT NULL) OR (kind = 'photo' AND image_key IS NOT NULL)
    )
);

CREATE INDEX IF NOT EXISTS fit_guides_user_category_idx ON fit_guides (user_id, category);
CREATE INDEX IF NOT EXISTS fit_guides_item_idx ON fit_guides (item_id);

CREATE TABLE IF NOT EXISTS fit_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category TEXT NOT NULL,
    position INT NOT NULL,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 32),
    rule TEXT NOT NULL CHECK (char_length(rule) BETWEEN 1 AND 160),
    guide_id UUID REFERENCES fit_guides (id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS fit_rules_user_category_idx ON fit_rules (user_id, category, position);

CREATE TABLE IF NOT EXISTS item_fit_photos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    pose TEXT NOT NULL CHECK (pose IN ('front', 'back', 'side', 'arms_up', 'sitting')),
    image_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (item_id, pose)
);

CREATE TABLE IF NOT EXISTS item_fit_checks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    job_id UUID,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'done', 'failed', 'saved', 'discarded')),
    level SMALLINT CHECK (level BETWEEN 1 AND 5),
    verdict TEXT,
    tip TEXT,
    findings JSONB NOT NULL DEFAULT '[]',
    rules JSONB NOT NULL DEFAULT '[]',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS item_fit_checks_item_idx ON item_fit_checks (item_id, created_at DESC);

CREATE TABLE IF NOT EXISTS item_fit_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    item_id UUID NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    level SMALLINT CHECK (level BETWEEN 1 AND 5),
    set_by TEXT CHECK (set_by IN ('ai', 'you')),
    check_id UUID REFERENCES item_fit_checks (id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS item_fit_events_item_idx ON item_fit_events (item_id, created_at DESC);

ALTER TABLE items
    ADD COLUMN IF NOT EXISTS fit_level SMALLINT CHECK (fit_level BETWEEN 1 AND 5),
    ADD COLUMN IF NOT EXISTS fit_set_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS fit_set_by TEXT CHECK (fit_set_by IN ('ai', 'you')),
    ADD COLUMN IF NOT EXISTS fit_check_id UUID REFERENCES item_fit_checks (id) ON DELETE SET NULL;

ALTER TABLE fit_guides ENABLE ROW LEVEL SECURITY;
ALTER TABLE fit_guides FORCE ROW LEVEL SECURITY;
CREATE POLICY fit_guides_owner ON fit_guides USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON fit_guides TO gothreads_app_user;

ALTER TABLE fit_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE fit_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY fit_rules_owner ON fit_rules USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON fit_rules TO gothreads_app_user;

ALTER TABLE item_fit_photos ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_fit_photos FORCE ROW LEVEL SECURITY;
CREATE POLICY item_fit_photos_owner ON item_fit_photos USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON item_fit_photos TO gothreads_app_user;

ALTER TABLE item_fit_checks ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_fit_checks FORCE ROW LEVEL SECURITY;
CREATE POLICY item_fit_checks_owner ON item_fit_checks USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON item_fit_checks TO gothreads_app_user;

ALTER TABLE item_fit_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_fit_events FORCE ROW LEVEL SECURITY;
CREATE POLICY item_fit_events_owner ON item_fit_events USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON item_fit_events TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE items
    DROP COLUMN IF EXISTS fit_check_id,
    DROP COLUMN IF EXISTS fit_set_by,
    DROP COLUMN IF EXISTS fit_set_at,
    DROP COLUMN IF EXISTS fit_level;
DROP TABLE IF EXISTS item_fit_events;
DROP TABLE IF EXISTS item_fit_checks;
DROP TABLE IF EXISTS item_fit_photos;
DROP TABLE IF EXISTS fit_rules;
DROP TABLE IF EXISTS fit_guides;
-- +goose StatementEnd
