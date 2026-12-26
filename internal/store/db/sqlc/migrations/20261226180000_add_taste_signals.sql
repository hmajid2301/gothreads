-- +goose Up
-- +goose StatementBegin
CREATE TABLE taste_signals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('swap_out', 'swap_in', 'skip_suggestion', 'pick_suggestion', 'rating', 'duel_win', 'duel_loss', 'reroll')),
    item_id UUID REFERENCES items (id) ON DELETE CASCADE,
    outfit_id UUID REFERENCES outfits (id) ON DELETE CASCADE,
    weight SMALLINT NOT NULL DEFAULT 1 CHECK (weight BETWEEN -10 AND 10),
    context JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX taste_signals_user_created_idx ON taste_signals (user_id, created_at DESC);
CREATE INDEX taste_signals_created_idx ON taste_signals (created_at);
CREATE INDEX taste_signals_item_idx ON taste_signals (item_id) WHERE item_id IS NOT NULL;
CREATE INDEX taste_signals_outfit_idx ON taste_signals (outfit_id) WHERE outfit_id IS NOT NULL;

ALTER TABLE taste_signals ENABLE ROW LEVEL SECURITY;
ALTER TABLE taste_signals FORCE ROW LEVEL SECURITY;
CREATE POLICY taste_signals_owner ON taste_signals USING (user_id = app_current_user_id());
GRANT SELECT, INSERT, UPDATE, DELETE ON taste_signals TO gothreads_app_user;

-- FORCE RLS also applies to the non-superuser migration owner that runs the SECURITY DEFINER function.
CREATE POLICY taste_signals_prune_select ON taste_signals FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY taste_signals_prune_delete ON taste_signals FOR DELETE TO CURRENT_USER USING (true);

CREATE FUNCTION public.prune_taste_signals()
RETURNS bigint
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    WITH deleted AS (
        DELETE FROM public.taste_signals s
        WHERE s.created_at < now() - interval '365 days'
        RETURNING 1
    )
    SELECT count(*) FROM deleted;
$$;
REVOKE ALL ON FUNCTION public.prune_taste_signals() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.prune_taste_signals() TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS public.prune_taste_signals();
DROP TABLE IF EXISTS taste_signals;
-- +goose StatementEnd
