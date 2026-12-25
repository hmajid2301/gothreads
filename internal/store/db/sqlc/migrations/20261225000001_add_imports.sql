-- +goose Up
-- +goose StatementBegin
CREATE TABLE imports (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status TEXT NOT NULL CHECK (status IN ('uploaded', 'running', 'done', 'failed')),
    stage TEXT NOT NULL DEFAULT '',
    zip_key TEXT NOT NULL,
    backup_key TEXT NOT NULL DEFAULT '',
    summary JSONB NOT NULL DEFAULT '{}',
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    backup_expires_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX imports_one_running ON imports (user_id) WHERE status = 'running';
CREATE INDEX imports_user_created_idx ON imports (user_id, created_at DESC);

GRANT SELECT, INSERT, UPDATE, DELETE ON imports TO gothreads_app_user;

ALTER TABLE imports ENABLE ROW LEVEL SECURITY;
ALTER TABLE imports FORCE ROW LEVEL SECURITY;

CREATE POLICY imports_owner ON imports USING (user_id = app_current_user_id());
-- FORCE RLS also applies to the non-superuser migration owner that runs the SECURITY DEFINER function.
CREATE POLICY imports_cleanup_listing ON imports FOR SELECT TO CURRENT_USER USING (true);

CREATE FUNCTION public.list_import_cleanup(batch int)
RETURNS TABLE (id uuid, user_id uuid, work text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    (SELECT i.id, i.user_id, 'stale_upload'
     FROM public.imports i
     WHERE i.status = 'uploaded' AND i.created_at < now() - interval '24 hours'
     ORDER BY i.created_at LIMIT batch)
    UNION ALL
    (SELECT i.id, i.user_id, 'expired_backup'
     FROM public.imports i
     WHERE i.backup_key <> '' AND i.backup_expires_at < now()
     ORDER BY i.backup_expires_at LIMIT batch)
    UNION ALL
    (SELECT i.id, i.user_id, 'stuck_running'
     FROM public.imports i
     WHERE i.status = 'running' AND i.started_at < now() - interval '2 hours'
     ORDER BY i.started_at LIMIT batch)
$$;
REVOKE ALL ON FUNCTION public.list_import_cleanup(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.list_import_cleanup(int) TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS public.list_import_cleanup(int);
DROP TABLE IF EXISTS imports;
-- +goose StatementEnd
