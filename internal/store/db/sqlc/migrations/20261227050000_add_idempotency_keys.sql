-- +goose Up
-- +goose StatementBegin
CREATE TABLE idempotency_keys (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key)
);
CREATE INDEX idempotency_keys_created_idx ON idempotency_keys (created_at);

ALTER TABLE idempotency_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE idempotency_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY idempotency_keys_owner ON idempotency_keys USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON idempotency_keys TO gothreads_app_user;

-- FORCE RLS also applies to the non-superuser migration owner that runs the SECURITY DEFINER function.
CREATE POLICY idempotency_keys_prune_select ON idempotency_keys FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY idempotency_keys_prune_delete ON idempotency_keys FOR DELETE TO CURRENT_USER USING (true);

CREATE FUNCTION public.prune_idempotency_keys()
RETURNS bigint
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    WITH deleted AS (
        DELETE FROM public.idempotency_keys k
        WHERE k.created_at < now() - interval '14 days'
        RETURNING 1
    )
    SELECT count(*) FROM deleted;
$$;
REVOKE ALL ON FUNCTION public.prune_idempotency_keys() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.prune_idempotency_keys() TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS public.prune_idempotency_keys();
DROP TABLE IF EXISTS idempotency_keys;
-- +goose StatementEnd
