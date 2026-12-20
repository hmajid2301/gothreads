-- +goose Up
-- +goose StatementBegin

CREATE FUNCTION public.upload_original_expired(
    job_missing boolean, status public.job_status, retried_as text, updated_at timestamptz
) RETURNS boolean
LANGUAGE sql STABLE PARALLEL SAFE SET search_path = pg_catalog, pg_temp AS $$
    SELECT job_missing
        OR COALESCE(retried_as, '') <> ''
        OR (status IN ('failed', 'needs_help') AND updated_at < now() - interval '7 days');
$$;

CREATE OR REPLACE FUNCTION public.list_upload_object_work(batch int)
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
     LIMIT GREATEST(0, LEAST(batch, 100)))
    UNION ALL
    (SELECT o.key, o.user_id, 'expired_original'
     FROM public.upload_objects o
     LEFT JOIN public.jobs j ON j.id = o.job_id
     WHERE o.state = 'owned' AND o.role = 'original'
       AND public.upload_original_expired(j.id IS NULL, j.status, j.payload->>'retried_as', j.updated_at)
     ORDER BY o.updated_at, o.key
     LIMIT GREATEST(0, LEAST(batch, 100)));
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.list_upload_object_work(batch int)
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
-- +goose StatementEnd
DROP FUNCTION public.upload_original_expired(boolean, public.job_status, text, timestamptz);
