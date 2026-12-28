-- +goose Up
-- +goose StatementBegin
-- The URL records the last checked cover; an empty string opts out after an edit saves no swatch.
ALTER TABLE items ADD COLUMN cover_colour_checked_url text;

CREATE INDEX items_cover_colour_pending_idx ON items (id)
    WHERE NULLIF(color_swatch, '') IS NULL AND image_url LIKE '/images/%'
        AND COALESCE(cover_colour_checked_url NOT IN ('', image_url), true);

CREATE FUNCTION public.list_cover_photos_needing_swatch(p_after uuid, p_limit int)
RETURNS TABLE (user_id uuid, item_id uuid, image_url text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT i.user_id, i.id, i.image_url
    FROM public.items i
    WHERE i.id > p_after AND NULLIF(i.color_swatch, '') IS NULL AND i.image_url LIKE '/images/%'
        AND COALESCE(i.cover_colour_checked_url NOT IN ('', i.image_url), true)
        AND (i.image_luminance_checked_at IS NULL OR i.image_luminance IS NOT NULL)
    ORDER BY i.id
    LIMIT GREATEST(0, LEAST(p_limit, 200));
$$;
REVOKE ALL ON FUNCTION public.list_cover_photos_needing_swatch(uuid, int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.list_cover_photos_needing_swatch(uuid, int) TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION public.list_cover_photos_needing_swatch(uuid, int);
DROP INDEX items_cover_colour_pending_idx;
ALTER TABLE items DROP COLUMN cover_colour_checked_url;
