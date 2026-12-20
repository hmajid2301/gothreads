-- +goose Up
-- +goose StatementBegin

CREATE TABLE public.upload_objects (
    key text PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES public.users (id) ON DELETE CASCADE,
    job_id uuid REFERENCES public.jobs (id) ON DELETE SET NULL,
    role text NOT NULL CHECK (role IN ('original', 'candidate')),
    state text NOT NULL DEFAULT 'owned' CHECK (state IN ('owned', 'adopted', 'claimed_for_delete', 'deleted')),
    delete_attempts int NOT NULL DEFAULT 0,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX upload_objects_job_id_idx ON public.upload_objects (job_id);
CREATE INDEX upload_objects_claimed_idx ON public.upload_objects (updated_at) WHERE state = 'claimed_for_delete';
CREATE INDEX upload_objects_owned_candidate_idx ON public.upload_objects (updated_at)
    WHERE state = 'owned' AND role = 'candidate';

ALTER TABLE public.upload_objects ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.upload_objects FORCE ROW LEVEL SECURITY;

CREATE POLICY upload_objects_owner ON public.upload_objects USING (user_id = app_current_user_id());

-- FORCE RLS also applies to the non-superuser migration owner.
CREATE POLICY upload_objects_cleanup_listing ON public.upload_objects FOR SELECT TO CURRENT_USER USING (true);

GRANT SELECT, INSERT, UPDATE ON public.upload_objects TO gothreads_app_user;

CREATE FUNCTION public.upload_candidate_orphaned(
    job_missing boolean, status public.job_status, retried_as text, failure_confirmed boolean
) RETURNS boolean
LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog, pg_temp AS $$
    SELECT job_missing
        OR status = 'completed'
        OR COALESCE(retried_as, '') <> ''
        OR (status = 'failed' AND COALESCE(failure_confirmed, false));
$$;

CREATE FUNCTION public.list_upload_object_work(batch int)
RETURNS TABLE (key text, user_id uuid, work text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    (SELECT o.key, o.user_id, 'delete'
     FROM public.upload_objects o
     WHERE o.state = 'claimed_for_delete'
     ORDER BY o.updated_at, o.key
     LIMIT GREATEST(0, LEAST(batch, 100)))
    UNION ALL
    (SELECT o.key, o.user_id, 'orphan'
     FROM public.upload_objects o
     LEFT JOIN public.jobs j ON j.id = o.job_id
     WHERE o.state = 'owned' AND o.role = 'candidate'
       AND public.upload_candidate_orphaned(j.id IS NULL, j.status, j.payload->>'retried_as', j.failure_confirmed)
     ORDER BY o.updated_at, o.key
     LIMIT GREATEST(0, LEAST(batch, 100)));
$$;

REVOKE ALL ON FUNCTION public.list_upload_object_work(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.list_upload_object_work(int) TO gothreads_app_user;

-- +goose StatementEnd

-- +goose Down
DROP FUNCTION public.list_upload_object_work(int);
DROP FUNCTION public.upload_candidate_orphaned(boolean, public.job_status, text, boolean);
DROP TABLE public.upload_objects;
