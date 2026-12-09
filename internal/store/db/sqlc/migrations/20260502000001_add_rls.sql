-- +goose Up
-- +goose StatementBegin

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'gothreads_app_user') THEN
        CREATE ROLE gothreads_app_user;
    END IF;
END
$$;

GRANT gothreads_app_user TO SESSION_USER;

GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO gothreads_app_user;
GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO gothreads_app_user;

CREATE OR REPLACE FUNCTION app_current_user_id() RETURNS uuid AS $$
BEGIN
    RETURN current_setting('app.current_user_id', true)::uuid;
EXCEPTION WHEN others THEN
    RETURN NULL;
END;
$$ LANGUAGE plpgsql STABLE SECURITY DEFINER;

ALTER TABLE items ENABLE ROW LEVEL SECURITY;
ALTER TABLE items FORCE ROW LEVEL SECURITY;

CREATE POLICY items_owner ON items USING (user_id = app_current_user_id());

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_email_key;
CREATE UNIQUE INDEX users_email_key ON users (email) WHERE email != '';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY IF EXISTS items_owner ON items;

ALTER TABLE items DISABLE ROW LEVEL SECURITY;

DO $$
BEGIN
    REVOKE ALL ON ALL TABLES IN SCHEMA public FROM gothreads_app_user;
EXCEPTION WHEN undefined_object THEN
    NULL;
END
$$;
DO $$
BEGIN
    REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM gothreads_app_user;
EXCEPTION WHEN undefined_object THEN
    NULL;
END
$$;
REVOKE gothreads_app_user FROM SESSION_USER;
DROP ROLE IF EXISTS gothreads_app_user;
DROP FUNCTION IF EXISTS app_current_user_id();

DROP INDEX IF EXISTS users_email_key;
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM users WHERE email = '' GROUP BY email HAVING COUNT(*) > 1) THEN
        ALTER TABLE users ADD CONSTRAINT users_email_key UNIQUE (email);
    END IF;
END
$$;
-- +goose StatementEnd
