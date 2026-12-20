-- +goose Up
-- +goose StatementBegin
ALTER TABLE public.upload_objects DROP CONSTRAINT upload_objects_role_check;
ALTER TABLE public.upload_objects ADD CONSTRAINT upload_objects_role_check CHECK (role IN ('original', 'candidate', 'replacement'));
CREATE INDEX upload_objects_owned_replacement_idx ON public.upload_objects (updated_at) WHERE state = 'owned' AND role = 'replacement';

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
     LIMIT GREATEST(0, LEAST(batch, 100)))
    UNION ALL
    (SELECT o.key, o.user_id, 'orphan'
     FROM public.upload_objects o
     WHERE o.state = 'owned' AND o.role = 'replacement' AND o.updated_at < now() - interval '1 hour'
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

DROP INDEX public.upload_objects_owned_replacement_idx;
ALTER TABLE public.upload_objects DROP CONSTRAINT upload_objects_role_check;
CREATE POLICY upload_objects_replacement_downgrade ON public.upload_objects FOR UPDATE TO CURRENT_USER
    USING (role = 'replacement') WITH CHECK (role = 'candidate');
UPDATE public.upload_objects SET role = 'candidate' WHERE role = 'replacement';
DROP POLICY upload_objects_replacement_downgrade ON public.upload_objects;
ALTER TABLE public.upload_objects ADD CONSTRAINT upload_objects_role_check CHECK (role IN ('original', 'candidate'));
-- +goose StatementEnd
