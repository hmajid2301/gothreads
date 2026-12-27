-- +goose Up
-- +goose StatementBegin
DROP POLICY jobs_upload_reconcile_listing ON public.jobs;
-- FORCE RLS also applies to the non-superuser migration owner.
CREATE POLICY jobs_upload_reconcile_listing ON public.jobs FOR SELECT TO CURRENT_USER
    USING (kind IN ('item.analyze_upload', 'item.import_link', 'item.photo'));

CREATE OR REPLACE FUNCTION public.list_unresolved_upload_jobs(batch int)
RETURNS TABLE (
    job_id uuid, user_id uuid, river_job_id bigint, river_state text,
    attempt smallint, max_attempts smallint, has_result boolean
)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT j.id, j.user_id, j.river_job_id, r.state::text, r.attempt, r.max_attempts, false
    FROM public.jobs j
    LEFT JOIN public.river_job r ON r.id = j.river_job_id
    WHERE j.kind IN ('item.analyze_upload', 'item.import_link', 'item.photo')
      AND j.status IN ('pending', 'queued', 'processing', 'retrying', 'failed')
      AND j.result IS NULL AND j.resource_id IS NULL
      AND COALESCE(j.payload->>'retried_as', '') = ''
      AND public.upload_reconcile_rule(j.status, r.state::text,
          COALESCE(j.payload->>'fail_reason', '') = 'blocked', j.needs_operator_at IS NOT NULL,
          j.failure_confirmed) IS NOT NULL
    ORDER BY j.updated_at, j.id
    LIMIT GREATEST(0, LEAST(batch, 100));
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP POLICY jobs_upload_reconcile_listing ON public.jobs;
-- FORCE RLS also applies to the non-superuser migration owner.
CREATE POLICY jobs_upload_reconcile_listing ON public.jobs FOR SELECT TO CURRENT_USER
    USING (kind IN ('item.analyze_upload', 'item.import_link'));

CREATE OR REPLACE FUNCTION public.list_unresolved_upload_jobs(batch int)
RETURNS TABLE (
    job_id uuid, user_id uuid, river_job_id bigint, river_state text,
    attempt smallint, max_attempts smallint, has_result boolean
)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT j.id, j.user_id, j.river_job_id, r.state::text, r.attempt, r.max_attempts, false
    FROM public.jobs j
    LEFT JOIN public.river_job r ON r.id = j.river_job_id
    WHERE j.kind IN ('item.analyze_upload', 'item.import_link')
      AND j.status IN ('pending', 'queued', 'processing', 'retrying', 'failed')
      AND j.result IS NULL AND j.resource_id IS NULL
      AND COALESCE(j.payload->>'retried_as', '') = ''
      AND public.upload_reconcile_rule(j.status, r.state::text,
          COALESCE(j.payload->>'fail_reason', '') = 'blocked', j.needs_operator_at IS NOT NULL,
          j.failure_confirmed) IS NOT NULL
    ORDER BY j.updated_at, j.id
    LIMIT GREATEST(0, LEAST(batch, 100));
$$;

-- +goose StatementEnd
