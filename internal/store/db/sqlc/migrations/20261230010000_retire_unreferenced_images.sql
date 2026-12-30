-- +goose Up
-- +goose StatementBegin
ALTER TABLE public.upload_objects DROP CONSTRAINT upload_objects_role_check;
ALTER TABLE public.upload_objects ADD CONSTRAINT upload_objects_role_check
    CHECK (role IN ('original', 'candidate', 'replacement', 'retired'));

CREATE INDEX items_image_url_idx ON public.items (image_url);
CREATE INDEX item_photos_image_url_idx ON public.item_photos (image_url);
CREATE INDEX item_fit_photos_image_key_idx ON public.item_fit_photos (image_key);
CREATE INDEX fit_guides_image_key_idx ON public.fit_guides (image_key) WHERE image_key IS NOT NULL;
CREATE INDEX item_repair_photos_image_url_idx ON public.item_repair_photos (image_url);
CREATE INDEX outfit_photos_image_url_idx ON public.outfit_photos (image_url);
CREATE INDEX outfit_days_photo_url_idx ON public.outfit_days (photo_url) WHERE photo_url IS NOT NULL;

-- FORCE RLS also applies to the non-superuser owner these SECURITY DEFINER functions run as.
CREATE POLICY item_fit_photos_image_listing ON public.item_fit_photos FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY fit_guides_image_listing ON public.fit_guides FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY item_repair_photos_image_listing ON public.item_repair_photos FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY outfit_photos_image_listing ON public.outfit_photos FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY outfit_days_image_listing ON public.outfit_days FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY jobs_image_listing ON public.jobs FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY upload_objects_retire_insert ON public.upload_objects FOR INSERT TO CURRENT_USER
    WITH CHECK (role = 'retired' AND state = 'claimed_for_delete');
CREATE POLICY upload_objects_retire_update ON public.upload_objects FOR UPDATE TO CURRENT_USER
    USING (state = 'adopted') WITH CHECK (state = 'claimed_for_delete');

CREATE FUNCTION public.image_key_in_use(key text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT EXISTS (SELECT 1 FROM public.items WHERE image_url = '/images/' || key)
        OR EXISTS (SELECT 1 FROM public.item_photos WHERE image_url = '/images/' || key)
        OR EXISTS (SELECT 1 FROM public.item_fit_photos WHERE image_key = key)
        OR EXISTS (SELECT 1 FROM public.fit_guides WHERE image_key = key)
        OR EXISTS (SELECT 1 FROM public.item_repair_photos WHERE image_url = '/images/' || key)
        OR EXISTS (SELECT 1 FROM public.outfit_photos WHERE image_url = '/images/' || key)
        OR EXISTS (SELECT 1 FROM public.outfit_days WHERE photo_url = '/images/' || key);
$$;

REVOKE ALL ON FUNCTION public.image_key_in_use(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.image_key_in_use(text) TO gothreads_app_user;

-- Deferred to commit so a photo moved to another row in the same transaction (cover swaps) is still in use.
CREATE FUNCTION public.retire_image_key() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $fn$
DECLARE
    old_value text := to_jsonb(OLD) ->> TG_ARGV[0];
    image_key text := old_value;
BEGIN
    IF TG_OP = 'UPDATE' AND (to_jsonb(NEW) ->> TG_ARGV[0]) IS NOT DISTINCT FROM old_value THEN
        RETURN NULL;
    END IF;
    IF TG_ARGV[1] = 'proxied' THEN
        image_key := CASE WHEN old_value LIKE '/images/%' THEN substr(old_value, 9) END;
    END IF;
    IF COALESCE(image_key, '') = ''
        OR NOT EXISTS (SELECT 1 FROM public.users WHERE id = OLD.user_id)
        OR public.image_key_in_use(image_key) THEN
        RETURN NULL;
    END IF;
    UPDATE public.upload_objects SET state = 'claimed_for_delete', updated_at = now()
    WHERE key = image_key AND state = 'adopted';
    IF NOT FOUND THEN
        INSERT INTO public.upload_objects (key, user_id, role, state)
        VALUES (image_key, OLD.user_id, 'retired', 'claimed_for_delete')
        ON CONFLICT (key) DO NOTHING;
    END IF;
    RETURN NULL;
END
$fn$;

CREATE CONSTRAINT TRIGGER items_retire_image AFTER UPDATE OF image_url OR DELETE ON public.items
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.retire_image_key('image_url', 'proxied');
CREATE CONSTRAINT TRIGGER item_photos_retire_image AFTER UPDATE OF image_url OR DELETE ON public.item_photos
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.retire_image_key('image_url', 'proxied');
CREATE CONSTRAINT TRIGGER item_fit_photos_retire_image AFTER UPDATE OF image_key OR DELETE ON public.item_fit_photos
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.retire_image_key('image_key', 'raw');
CREATE CONSTRAINT TRIGGER fit_guides_retire_image AFTER UPDATE OF image_key OR DELETE ON public.fit_guides
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.retire_image_key('image_key', 'raw');
CREATE CONSTRAINT TRIGGER item_repair_photos_retire_image AFTER UPDATE OF image_url OR DELETE ON public.item_repair_photos
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.retire_image_key('image_url', 'proxied');
CREATE CONSTRAINT TRIGGER outfit_photos_retire_image AFTER UPDATE OF image_url OR DELETE ON public.outfit_photos
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.retire_image_key('image_url', 'proxied');
CREATE CONSTRAINT TRIGGER outfit_days_retire_image AFTER UPDATE OF photo_url OR DELETE ON public.outfit_days
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.retire_image_key('photo_url', 'proxied');

CREATE FUNCTION public.list_referenced_image_keys() RETURNS SETOF text
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT substr(image_url, 9) FROM public.items WHERE image_url LIKE '/images/%'
    UNION SELECT substr(image_url, 9) FROM public.item_photos WHERE image_url LIKE '/images/%'
    UNION SELECT image_key FROM public.item_fit_photos
    UNION SELECT image_key FROM public.fit_guides WHERE image_key IS NOT NULL
    UNION SELECT substr(image_url, 9) FROM public.item_repair_photos WHERE image_url LIKE '/images/%'
    UNION SELECT substr(image_url, 9) FROM public.outfit_photos WHERE image_url LIKE '/images/%'
    UNION SELECT substr(photo_url, 9) FROM public.outfit_days WHERE photo_url LIKE '/images/%'
    UNION SELECT key FROM public.upload_objects WHERE state <> 'deleted'
    UNION SELECT CASE WHEN v LIKE '/images/%' THEN substr(v, 9) ELSE v END
    FROM public.jobs j,
        LATERAL (SELECT jsonb_path_query(COALESCE(j.payload, '{}'::jsonb), 'strict $.** ? (@.type() == "string")') #>> '{}' AS v) s
    WHERE j.status NOT IN ('completed', 'cancelled');
$$;

REVOKE ALL ON FUNCTION public.list_referenced_image_keys() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.list_referenced_image_keys() TO gothreads_app_user;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION public.list_referenced_image_keys();
DROP TRIGGER outfit_days_retire_image ON public.outfit_days;
DROP TRIGGER outfit_photos_retire_image ON public.outfit_photos;
DROP TRIGGER item_repair_photos_retire_image ON public.item_repair_photos;
DROP TRIGGER fit_guides_retire_image ON public.fit_guides;
DROP TRIGGER item_fit_photos_retire_image ON public.item_fit_photos;
DROP TRIGGER item_photos_retire_image ON public.item_photos;
DROP TRIGGER items_retire_image ON public.items;
DROP FUNCTION public.retire_image_key();
DROP FUNCTION public.image_key_in_use(text);
DROP POLICY upload_objects_retire_update ON public.upload_objects;
DROP POLICY upload_objects_retire_insert ON public.upload_objects;
DROP POLICY jobs_image_listing ON public.jobs;
DROP POLICY outfit_days_image_listing ON public.outfit_days;
DROP POLICY outfit_photos_image_listing ON public.outfit_photos;
DROP POLICY item_repair_photos_image_listing ON public.item_repair_photos;
DROP POLICY fit_guides_image_listing ON public.fit_guides;
DROP POLICY item_fit_photos_image_listing ON public.item_fit_photos;
DROP INDEX public.outfit_days_photo_url_idx;
DROP INDEX public.outfit_photos_image_url_idx;
DROP INDEX public.item_repair_photos_image_url_idx;
DROP INDEX public.fit_guides_image_key_idx;
DROP INDEX public.item_fit_photos_image_key_idx;
DROP INDEX public.item_photos_image_url_idx;
DROP INDEX public.items_image_url_idx;
ALTER TABLE public.upload_objects NO FORCE ROW LEVEL SECURITY;
DELETE FROM public.upload_objects WHERE role = 'retired';
ALTER TABLE public.upload_objects FORCE ROW LEVEL SECURITY;
ALTER TABLE public.upload_objects DROP CONSTRAINT upload_objects_role_check;
ALTER TABLE public.upload_objects ADD CONSTRAINT upload_objects_role_check CHECK (role IN ('original', 'candidate', 'replacement'));
-- +goose StatementEnd
