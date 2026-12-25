-- +goose Up
-- +goose StatementBegin
CREATE TABLE item_embeddings (
    item_id uuid PRIMARY KEY REFERENCES items (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    model text NOT NULL,
    dims int NOT NULL CHECK (dims > 0),
    image_key text NOT NULL,
    embedding real[] NOT NULL CHECK (cardinality(embedding) = dims),
    embedded_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX item_embeddings_user_model_idx ON item_embeddings (user_id, model, dims);
CREATE INDEX jobs_item_embed_resource_idx ON jobs (resource_id) WHERE kind = 'item.embed';

GRANT SELECT, INSERT, UPDATE, DELETE ON item_embeddings TO gothreads_app_user;

ALTER TABLE item_embeddings ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_embeddings FORCE ROW LEVEL SECURITY;

CREATE POLICY item_embeddings_owner ON item_embeddings USING (user_id = app_current_user_id());

-- FORCE RLS also applies to the non-superuser migration owner that runs the SECURITY DEFINER functions.
CREATE POLICY items_embedding_listing ON public.items FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY item_embeddings_sweep_select ON public.item_embeddings FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY item_embeddings_sweep_delete ON public.item_embeddings FOR DELETE TO CURRENT_USER USING (true);
CREATE POLICY jobs_item_embed_sweep_select ON public.jobs FOR SELECT TO CURRENT_USER USING (kind = 'item.embed');
CREATE POLICY jobs_item_embed_sweep_delete ON public.jobs FOR DELETE TO CURRENT_USER USING (kind = 'item.embed');

CREATE FUNCTION public.list_items_needing_embedding(p_model text, p_dims int, p_limit int)
RETURNS TABLE (item_id uuid, user_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT i.id, i.user_id
    FROM public.items i
    LEFT JOIN public.item_embeddings e ON e.item_id = i.id
    WHERE COALESCE(i.image_url, '') <> ''
      AND (e.item_id IS NULL OR e.image_key <> i.image_url OR e.model <> p_model OR e.dims <> p_dims)
      AND NOT EXISTS (
          SELECT 1 FROM public.jobs j
          WHERE j.kind = 'item.embed' AND j.resource_id = i.id
            AND (j.status IN ('pending', 'queued', 'processing')
                OR (j.status = 'failed' AND j.updated_at > now() - interval '1 hour'))
      )
    ORDER BY i.updated_at, i.id
    LIMIT GREATEST(0, LEAST(p_limit, 200));
$$;

CREATE FUNCTION public.delete_orphan_item_embeddings()
RETURNS bigint
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    WITH deleted AS (
        DELETE FROM public.item_embeddings e
        USING public.items i
        WHERE i.id = e.item_id AND COALESCE(i.image_url, '') = ''
        RETURNING 1
    )
    SELECT count(*) FROM deleted;
$$;

CREATE FUNCTION public.prune_item_embed_jobs()
RETURNS bigint
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    WITH deleted AS (
        DELETE FROM public.jobs j
        WHERE j.kind = 'item.embed'
          AND ((j.status = 'completed' AND j.updated_at < now() - interval '1 day')
            OR (j.status = 'failed' AND j.updated_at < now() - interval '7 days'))
        RETURNING 1
    )
    SELECT count(*) FROM deleted;
$$;

REVOKE ALL ON FUNCTION public.list_items_needing_embedding(text, int, int) FROM PUBLIC;
REVOKE ALL ON FUNCTION public.delete_orphan_item_embeddings() FROM PUBLIC;
REVOKE ALL ON FUNCTION public.prune_item_embed_jobs() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.list_items_needing_embedding(text, int, int) TO gothreads_app_user;
GRANT EXECUTE ON FUNCTION public.delete_orphan_item_embeddings() TO gothreads_app_user;
GRANT EXECUTE ON FUNCTION public.prune_item_embed_jobs() TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS public.prune_item_embed_jobs();
DROP FUNCTION IF EXISTS public.delete_orphan_item_embeddings();
DROP FUNCTION IF EXISTS public.list_items_needing_embedding(text, int, int);
DROP POLICY IF EXISTS jobs_item_embed_sweep_delete ON public.jobs;
DROP POLICY IF EXISTS jobs_item_embed_sweep_select ON public.jobs;
DROP POLICY IF EXISTS items_embedding_listing ON public.items;
DROP INDEX IF EXISTS jobs_item_embed_resource_idx;
DROP TABLE IF EXISTS item_embeddings;
-- +goose StatementEnd
