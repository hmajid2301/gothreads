-- +goose Up
-- +goose StatementBegin

ALTER TABLE public.jobs
    ADD COLUMN needs_operator_at timestamptz,
    ADD COLUMN operator_reason text,
    ADD COLUMN failure_confirmed boolean NOT NULL DEFAULT false;

-- FORCE RLS also applies to the non-superuser migration owner.
CREATE POLICY jobs_upload_reconcile_listing ON public.jobs FOR SELECT TO CURRENT_USER
    USING (kind IN ('item.analyze_upload', 'item.import_link'));

CREATE FUNCTION public.upload_reconcile_rule(
    app_status public.job_status, river_state text, blocked boolean, flagged boolean, failure_confirmed boolean
) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE SET search_path = pg_catalog, pg_temp AS $$
    SELECT CASE
        WHEN river_state IN ('discarded', 'cancelled') AND blocked AND app_status <> 'needs_help' THEN 'needs_help'
        WHEN river_state IN ('discarded', 'cancelled') AND NOT blocked AND (app_status <> 'failed' OR NOT failure_confirmed) THEN 'failed'
        WHEN river_state IN ('available', 'scheduled', 'retryable') AND app_status = 'failed' THEN 'retrying'
        WHEN river_state IS NULL AND NOT flagged AND NOT failure_confirmed THEN 'river_missing'
        WHEN river_state = 'completed' AND NOT flagged THEN 'river_completed_without_result'
    END;
$$;

CREATE FUNCTION public.list_unresolved_upload_jobs(batch int)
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

REVOKE ALL ON FUNCTION public.list_unresolved_upload_jobs(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.list_unresolved_upload_jobs(int) TO gothreads_app_user;

-- +goose StatementEnd

-- +goose Down
DROP FUNCTION public.list_unresolved_upload_jobs(int);
DROP FUNCTION public.upload_reconcile_rule(public.job_status, text, boolean, boolean, boolean);
DROP POLICY jobs_upload_reconcile_listing ON public.jobs;
ALTER TABLE public.jobs DROP COLUMN needs_operator_at, DROP COLUMN operator_reason, DROP COLUMN failure_confirmed;
