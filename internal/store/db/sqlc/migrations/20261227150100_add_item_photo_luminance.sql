-- +goose Up
-- +goose StatementBegin
-- NULL luminance means unknown: not measured yet, or the photo kept its background. *_checked_at marks a measured photo.
ALTER TABLE items
    ADD COLUMN image_luminance real,
    ADD COLUMN image_luminance_checked_at timestamptz;
ALTER TABLE item_photos
    ADD COLUMN photo_luminance real,
    ADD COLUMN photo_luminance_checked_at timestamptz;

CREATE INDEX items_image_luminance_unchecked_idx ON items (id) WHERE image_luminance_checked_at IS NULL AND image_url LIKE '/images/%';
CREATE INDEX item_photos_luminance_unchecked_idx ON item_photos (id) WHERE photo_luminance_checked_at IS NULL AND image_url LIKE '/images/%';

-- A new image that arrives without its own measurement goes back to unknown.
CREATE FUNCTION public.reset_item_image_light() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.image_url IS DISTINCT FROM OLD.image_url AND NEW.image_luminance_checked_at IS NOT DISTINCT FROM OLD.image_luminance_checked_at THEN
        NEW.image_luminance := NULL;
        NEW.image_luminance_checked_at := NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER items_reset_image_light BEFORE UPDATE OF image_url ON items
    FOR EACH ROW EXECUTE FUNCTION public.reset_item_image_light();

CREATE FUNCTION public.reset_item_photo_light() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.image_url IS DISTINCT FROM OLD.image_url AND NEW.photo_luminance_checked_at IS NOT DISTINCT FROM OLD.photo_luminance_checked_at THEN
        NEW.photo_luminance := NULL;
        NEW.photo_luminance_checked_at := NULL;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER item_photos_reset_photo_light BEFORE UPDATE OF image_url ON item_photos
    FOR EACH ROW EXECUTE FUNCTION public.reset_item_photo_light();

-- FORCE RLS also applies to the non-superuser migration owner that runs the SECURITY DEFINER function.
CREATE POLICY item_photos_light_listing ON public.item_photos FOR SELECT TO CURRENT_USER USING (true);

CREATE FUNCTION public.list_photos_needing_light(p_limit int)
RETURNS TABLE (user_id uuid, item_id uuid, photo_id uuid, image_url text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    (SELECT i.user_id, i.id, NULL::uuid, i.image_url
     FROM public.items i
     WHERE i.image_luminance_checked_at IS NULL AND i.image_url LIKE '/images/%'
     ORDER BY i.id
     LIMIT GREATEST(0, LEAST(p_limit, 200)))
    UNION ALL
    (SELECT p.user_id, p.item_id, p.id, p.image_url
     FROM public.item_photos p
     WHERE p.photo_luminance_checked_at IS NULL AND p.image_url LIKE '/images/%'
     ORDER BY p.id
     LIMIT GREATEST(0, LEAST(p_limit, 200)));
$$;
REVOKE ALL ON FUNCTION public.list_photos_needing_light(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.list_photos_needing_light(int) TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS public.list_photos_needing_light(int);
DROP POLICY IF EXISTS item_photos_light_listing ON public.item_photos;
DROP TRIGGER IF EXISTS item_photos_reset_photo_light ON item_photos;
DROP FUNCTION IF EXISTS public.reset_item_photo_light();
DROP TRIGGER IF EXISTS items_reset_image_light ON items;
DROP FUNCTION IF EXISTS public.reset_item_image_light();
ALTER TABLE item_photos DROP COLUMN IF EXISTS photo_luminance_checked_at, DROP COLUMN IF EXISTS photo_luminance;
ALTER TABLE items DROP COLUMN IF EXISTS image_luminance_checked_at, DROP COLUMN IF EXISTS image_luminance;
-- +goose StatementEnd
