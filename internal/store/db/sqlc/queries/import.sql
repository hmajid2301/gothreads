-- name: CreateImport :one
INSERT INTO imports (id, user_id, status, zip_key, summary)
VALUES (sqlc.arg(id), app_current_user_id(), 'uploaded', sqlc.arg(zip_key), sqlc.arg(summary))
RETURNING *;

-- name: GetImport :one
SELECT * FROM imports WHERE id = sqlc.arg(id) AND user_id = app_current_user_id();

-- name: ListImportBackups :many
SELECT * FROM imports
WHERE user_id = app_current_user_id() AND backup_key <> '' AND backup_expires_at > now()
ORDER BY created_at DESC, id;

-- name: StartImport :execrows
UPDATE imports SET status = 'running', stage = 'queued', error = '', started_at = now()
WHERE id = sqlc.arg(id) AND user_id = app_current_user_id() AND status = 'uploaded';

-- name: SetImportStage :execrows
UPDATE imports SET stage = sqlc.arg(stage) WHERE id = sqlc.arg(id) AND user_id = app_current_user_id() AND status = 'running';

-- name: SetImportBackup :exec
UPDATE imports SET backup_key = sqlc.arg(backup_key), backup_expires_at = sqlc.arg(backup_expires_at)
WHERE id = sqlc.arg(id) AND user_id = app_current_user_id();

-- name: FinishImport :execrows
UPDATE imports SET status = sqlc.arg(status), stage = sqlc.arg(stage), error = sqlc.arg(error), zip_key = sqlc.arg(zip_key), finished_at = now()
WHERE id = sqlc.arg(id) AND user_id = app_current_user_id() AND status = 'running';

-- name: DeleteStaleImport :exec
DELETE FROM imports WHERE id = sqlc.arg(id) AND user_id = app_current_user_id() AND status = 'uploaded';

-- name: ClearImportBackup :exec
UPDATE imports SET backup_key = '', backup_expires_at = NULL WHERE id = sqlc.arg(id) AND user_id = app_current_user_id();

-- name: FailStuckImport :execrows
UPDATE imports SET status = 'failed', error = 'timed out', zip_key = '', finished_at = now()
WHERE id = sqlc.arg(id) AND user_id = app_current_user_id() AND status = 'running';

-- name: ImportRunning :one
SELECT EXISTS (SELECT 1 FROM imports WHERE user_id = app_current_user_id() AND status = 'running');

-- name: ListImportCleanup :many
SELECT id::uuid AS id, user_id::uuid AS user_id, work::text AS work FROM public.list_import_cleanup(sqlc.arg(batch)::int);

-- name: ListUserActiveRiverJobs :many
SELECT id FROM river_job
WHERE args->>'user_id' = sqlc.arg(user_id)::text
  AND state IN ('available', 'scheduled', 'retryable', 'running', 'pending')
  AND args->>'kind' <> ALL (sqlc.arg(keep_kinds)::text[]);

-- name: ListImageKeys :many
SELECT substr(image_url, 9)::text AS key FROM items WHERE user_id = app_current_user_id() AND image_url LIKE '/images/%'
UNION
SELECT substr(image_url, 9)::text FROM item_photos WHERE user_id = app_current_user_id() AND image_url LIKE '/images/%'
UNION
SELECT image_key FROM item_fit_photos WHERE user_id = app_current_user_id()
UNION
SELECT image_key FROM fit_guides WHERE user_id = app_current_user_id() AND image_key IS NOT NULL
UNION
SELECT substr(image_url, 9)::text FROM item_repair_photos WHERE user_id = app_current_user_id() AND image_url LIKE '/images/%'
UNION
SELECT substr(image_url, 9)::text FROM outfit_photos WHERE user_id = app_current_user_id() AND image_url LIKE '/images/%'
UNION
SELECT substr(photo_url, 9)::text FROM outfit_days WHERE user_id = app_current_user_id() AND photo_url LIKE '/images/%';

-- name: WipeUserShareLinks :exec
DELETE FROM share_links WHERE user_id = app_current_user_id();

-- name: WipeUserWashEvents :exec
DELETE FROM wash_events WHERE user_id = app_current_user_id();

-- name: WipeUserWearHistory :exec
DELETE FROM wear_history WHERE user_id = app_current_user_id();

-- name: WipeUserOutfitDayOccasions :exec
DELETE FROM outfit_day_occasions WHERE user_id = app_current_user_id();

-- name: WipeUserOutfitDayItems :exec
DELETE FROM outfit_day_items WHERE user_id = app_current_user_id();

-- name: WipeUserOutfitDays :exec
DELETE FROM outfit_days WHERE user_id = app_current_user_id();

-- name: WipeUserTrips :exec
DELETE FROM trips WHERE user_id = app_current_user_id();

-- name: WipeUserWants :exec
DELETE FROM wants WHERE user_id = app_current_user_id();

-- name: WipeUserCollectionItems :exec
DELETE FROM collection_items WHERE user_id = app_current_user_id();

-- name: WipeUserCollections :exec
DELETE FROM collections WHERE user_id = app_current_user_id();

-- name: WipeUserInsightStates :exec
DELETE FROM insight_states WHERE user_id = app_current_user_id();

-- name: WipeUserColourOverrides :exec
DELETE FROM colour_overrides WHERE user_id = app_current_user_id();

-- name: WipeUserRepairPhotos :exec
DELETE FROM item_repair_photos WHERE user_id = app_current_user_id();

-- name: WipeUserRepairs :exec
DELETE FROM item_repairs WHERE user_id = app_current_user_id();

-- name: WipeUserFitEvents :exec
DELETE FROM item_fit_events WHERE user_id = app_current_user_id();

-- name: WipeUserFitPhotos :exec
DELETE FROM item_fit_photos WHERE user_id = app_current_user_id();

-- name: WipeUserFitRules :exec
DELETE FROM fit_rules WHERE user_id = app_current_user_id();

-- name: WipeUserFitChecks :exec
DELETE FROM item_fit_checks WHERE user_id = app_current_user_id();

-- name: WipeUserFitGuides :exec
DELETE FROM fit_guides WHERE user_id = app_current_user_id();

-- name: WipeUserItemPhotos :exec
DELETE FROM item_photos WHERE user_id = app_current_user_id();

-- name: WipeUserOutfitPhotos :exec
DELETE FROM outfit_photos WHERE user_id = app_current_user_id();

-- name: WipeUserOutfitTags :exec
DELETE FROM outfit_tags WHERE user_id = app_current_user_id();

-- name: WipeUserOutfits :exec
DELETE FROM outfits WHERE user_id = app_current_user_id();

-- name: WipeUserItemEmbeddings :exec
DELETE FROM item_embeddings WHERE user_id = app_current_user_id();

-- name: WipeUserItems :exec
DELETE FROM items WHERE user_id = app_current_user_id();

-- name: WipeUserOccasions :exec
DELETE FROM occasions WHERE user_id = app_current_user_id();

-- name: WipeUserJobs :exec
DELETE FROM jobs WHERE user_id = app_current_user_id();

-- name: WipeUserBodyMeasurements :exec
DELETE FROM body_measurements WHERE user_id = app_current_user_id();

-- name: WipeUserMySizes :exec
DELETE FROM my_sizes WHERE user_id = app_current_user_id();

-- name: WipeUserCategoryLaundryThresholds :exec
DELETE FROM category_laundry_thresholds WHERE user_id = app_current_user_id();

-- name: WipeUserSettings :exec
DELETE FROM user_settings WHERE user_id = app_current_user_id();

-- name: ImportUserLaundryThreshold :exec
UPDATE users SET laundry_threshold = sqlc.arg(laundry_threshold), updated_at = now() WHERE id = app_current_user_id();

-- name: ImportUserSettings :exec
INSERT INTO user_settings (user_id, location_name, latitude, longitude, location_timezone, builder_hide_accessories, units, min_fit, taste_enabled)
VALUES (app_current_user_id(), sqlc.narg(location_name), sqlc.narg(latitude), sqlc.narg(longitude), sqlc.narg(location_timezone), sqlc.arg(builder_hide_accessories), sqlc.arg(units), sqlc.arg(min_fit), sqlc.arg(taste_enabled));

-- name: ImportCategoryLaundryThreshold :exec
INSERT INTO category_laundry_thresholds (user_id, category, threshold) VALUES (app_current_user_id(), sqlc.arg(category), sqlc.arg(threshold));

-- name: ImportBodyMeasurement :exec
INSERT INTO body_measurements (user_id, kind, value, updated_at) VALUES (app_current_user_id(), sqlc.arg(kind), sqlc.arg(value), sqlc.arg(updated_at));

-- name: ImportMySize :exec
INSERT INTO my_sizes (user_id, category, size_system, size_value, brand) VALUES (app_current_user_id(), sqlc.arg(category), sqlc.arg(size_system), sqlc.arg(size_value), sqlc.arg(brand));

-- name: ImportOccasion :exec
INSERT INTO occasions (id, user_id, name, archived_at) VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(name), sqlc.narg(archived_at));

-- name: ImportItem :exec
INSERT INTO items (
    id, user_id, name, description, category, accessory_type, outerwear_type, brand, color, color_swatch, image_url,
    size_system, size_value, size_extra, size_fit, size_fit_note, materials, washing_details, care_instructions, care_ai,
    price_minor, currency, source_url, acquired_on, wear_count, wears_since_wash, laundry_threshold, outdoor_layer,
    favourite, seasons, is_draft, in_wash, in_wash_since, fit_level, fit_set_by, fit_set_at, archived_at, archived_note,
    archive_destination, archive_why, archive_amount_minor, archive_currency, left_on, formality, formality_reviewed_at, retailer,
    created_at, updated_at
) VALUES (
    sqlc.arg(id), app_current_user_id(), sqlc.arg(name), sqlc.narg(description), sqlc.arg(category), sqlc.narg(accessory_type), sqlc.narg(outerwear_type),
    sqlc.narg(brand), sqlc.narg(color), sqlc.narg(color_swatch), sqlc.narg(image_url),
    sqlc.narg(size_system), sqlc.narg(size_value), sqlc.arg(size_extra), sqlc.narg(size_fit), sqlc.narg(size_fit_note),
    sqlc.arg(materials), sqlc.narg(washing_details), sqlc.arg(care_instructions), sqlc.narg(care_ai),
    sqlc.narg(price_minor), sqlc.narg(currency), sqlc.narg(source_url), sqlc.narg(acquired_on), 0, sqlc.arg(wears_since_wash),
    sqlc.narg(laundry_threshold), sqlc.narg(outdoor_layer), sqlc.arg(favourite), sqlc.arg(seasons), sqlc.arg(is_draft), sqlc.arg(in_wash),
    CASE WHEN sqlc.arg(in_wash)::boolean THEN coalesce(sqlc.narg(in_wash_since)::timestamptz, now()) END,
    sqlc.narg(fit_level), sqlc.narg(fit_set_by), sqlc.narg(fit_set_at), sqlc.narg(archived_at), sqlc.narg(archived_note),
    sqlc.narg(archive_destination), sqlc.narg(archive_why), sqlc.narg(archive_amount_minor), sqlc.narg(archive_currency),
    sqlc.narg(left_on), sqlc.narg(formality), sqlc.narg(formality_reviewed_at), sqlc.narg(retailer), sqlc.arg(created_at), sqlc.arg(updated_at)
);

-- name: ImportItemPhoto :exec
INSERT INTO item_photos (id, user_id, item_id, image_url) VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(item_id), sqlc.arg(image_url));

-- name: ImportFitPhoto :exec
INSERT INTO item_fit_photos (user_id, item_id, pose, image_key) VALUES (app_current_user_id(), sqlc.arg(item_id), sqlc.arg(pose), sqlc.arg(image_key));

-- name: ImportFitGuide :exec
INSERT INTO fit_guides (id, user_id, category, item_id, kind, url, image_key, title, content, created_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(category), sqlc.narg(item_id), sqlc.arg(kind), sqlc.narg(url), sqlc.narg(image_key), sqlc.arg(title), sqlc.narg(content), sqlc.arg(created_at));

-- name: ImportFitRule :exec
INSERT INTO fit_rules (id, user_id, category, position, name, rule, guide_id, created_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(category), sqlc.arg(position), sqlc.arg(name), sqlc.arg(rule), sqlc.narg(guide_id), sqlc.arg(created_at));

-- name: ImportFitCheck :exec
INSERT INTO item_fit_checks (id, user_id, item_id, status, level, verdict, tip, findings, rules, saved_level, created_at, finished_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(item_id), sqlc.arg(status), sqlc.narg(level), sqlc.narg(verdict), sqlc.narg(tip),
    sqlc.arg(findings), sqlc.arg(rules), sqlc.narg(saved_level), sqlc.arg(created_at), sqlc.narg(finished_at));

-- name: ImportFitEvent :exec
INSERT INTO item_fit_events (id, user_id, item_id, level, set_by, check_id, created_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(item_id), sqlc.narg(level), sqlc.narg(set_by), sqlc.narg(check_id), sqlc.arg(created_at));

-- name: ImportItemLinks :exec
UPDATE items SET group_id = sqlc.narg(group_id), fit_check_id = sqlc.narg(fit_check_id)
WHERE id = sqlc.arg(id) AND user_id = app_current_user_id();

-- name: ImportRepair :exec
INSERT INTO item_repairs (id, user_id, item_id, kind, description, cost_minor, currency, done_by, dropped_on, due_on, done_on, created_at, updated_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(item_id), sqlc.arg(kind), sqlc.arg(description), sqlc.narg(cost_minor), sqlc.narg(currency),
    sqlc.narg(done_by), sqlc.narg(dropped_on), sqlc.narg(due_on), sqlc.narg(done_on), sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: ImportRepairPhoto :exec
INSERT INTO item_repair_photos (id, user_id, repair_id, stage, image_url) VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(repair_id), sqlc.arg(stage), sqlc.arg(image_url));

-- name: ImportOutfit :exec
INSERT INTO outfits (id, user_id, name, description, favourite, seasons, is_draft, manual_rating, created_at, updated_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(name), sqlc.narg(description), sqlc.arg(favourite), sqlc.arg(seasons), sqlc.arg(is_draft), sqlc.narg(manual_rating), sqlc.arg(created_at), sqlc.arg(created_at));

-- name: ImportOutfitItem :exec
INSERT INTO outfit_items (outfit_id, item_id, position) VALUES (sqlc.arg(outfit_id), sqlc.arg(item_id), sqlc.arg(position));

-- name: ImportOutfitTag :exec
INSERT INTO outfit_tags (user_id, outfit_id, tag) VALUES (app_current_user_id(), sqlc.arg(outfit_id), sqlc.arg(tag));

-- name: ImportOutfitPhoto :exec
INSERT INTO outfit_photos (id, user_id, outfit_id, image_url) VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(outfit_id), sqlc.arg(image_url));

-- name: ImportOutfitDay :exec
INSERT INTO outfit_days (id, user_id, worn_on, outfit_id, status, photo_url, label, is_main, created_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(worn_on), sqlc.arg(outfit_id), sqlc.arg(status), sqlc.narg(photo_url), sqlc.narg(label), sqlc.arg(is_main), sqlc.arg(created_at));

-- name: ImportOutfitDayItem :exec
INSERT INTO outfit_day_items (user_id, entry_id, item_id, position) VALUES (app_current_user_id(), sqlc.arg(entry_id), sqlc.arg(item_id), sqlc.arg(position));

-- name: ImportOutfitDayOccasion :exec
INSERT INTO outfit_day_occasions (user_id, entry_id, occasion_id) VALUES (app_current_user_id(), sqlc.arg(entry_id), sqlc.arg(occasion_id));

-- name: ImportWear :exec
INSERT INTO wear_history (id, user_id, item_id, worn_on, source, notes, calendar_entry_id, created_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(item_id), sqlc.arg(worn_on), sqlc.arg(source), sqlc.narg(notes), sqlc.narg(calendar_entry_id), sqlc.arg(created_at));

-- name: ImportWashEvent :exec
INSERT INTO wash_events (id, user_id, item_id, washed_on, wears_before, created_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(item_id), sqlc.arg(washed_on), sqlc.arg(wears_before), sqlc.arg(created_at));

-- name: ImportInsightState :exec
INSERT INTO insight_states (user_id, insight_key, rule, state, action, snooze_until, created_at, updated_at)
VALUES (app_current_user_id(), sqlc.arg(insight_key), sqlc.arg(rule), sqlc.arg(state), sqlc.narg(action), sqlc.narg(snooze_until), sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: ImportColourOverride :exec
INSERT INTO colour_overrides (user_id, swatch_a, swatch_b, verdict, created_at) VALUES (app_current_user_id(), sqlc.arg(swatch_a), sqlc.arg(swatch_b), sqlc.arg(verdict), sqlc.arg(created_at));

-- name: ImportCollection :exec
INSERT INTO collections (id, user_id, name, description, season, target_count, created_at, updated_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(name), sqlc.arg(description), sqlc.narg(season), sqlc.narg(target_count), sqlc.arg(created_at), sqlc.arg(updated_at));

-- name: ImportCollectionItem :exec
INSERT INTO collection_items (collection_id, item_id, user_id, added_at) VALUES (sqlc.arg(collection_id), sqlc.arg(item_id), app_current_user_id(), sqlc.arg(added_at));

-- name: ImportTrip :exec
INSERT INTO trips (id, user_id, destination, depart_on, return_on, bag, shoe_cap, prompt, plan_version, latitude, longitude, wash_prompt_dismissed)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(destination), sqlc.arg(depart_on), sqlc.arg(return_on), sqlc.arg(bag), sqlc.narg(shoe_cap),
    sqlc.arg(prompt), sqlc.arg(plan_version), sqlc.narg(latitude), sqlc.narg(longitude), sqlc.arg(wash_prompt_dismissed));

-- name: ImportTripItem :exec
INSERT INTO trip_items (trip_id, item_id, extra, worn, packed, laundry_ignored)
VALUES (sqlc.arg(trip_id), sqlc.arg(item_id), sqlc.arg(extra), sqlc.arg(worn), sqlc.arg(packed), sqlc.arg(laundry_ignored));

-- name: ImportTripLook :exec
INSERT INTO trip_looks (trip_id, look_date, title) VALUES (sqlc.arg(trip_id), sqlc.arg(look_date), sqlc.arg(title));

-- name: ImportTripLookItem :exec
INSERT INTO trip_look_items (trip_id, look_date, item_id) VALUES (sqlc.arg(trip_id), sqlc.arg(look_date), sqlc.arg(item_id));

-- name: ImportTripDayDraft :exec
INSERT INTO trip_day_drafts (trip_id, day, outfit_id) VALUES (sqlc.arg(trip_id), sqlc.arg(day), sqlc.arg(outfit_id));

-- name: ImportWant :exec
INSERT INTO wants (id, user_id, kind, name, notes, brand, category, size_system, size_value, fit_line, swatch, formality, created_at)
VALUES (sqlc.arg(id), app_current_user_id(), sqlc.arg(kind), sqlc.arg(name), sqlc.arg(notes), sqlc.narg(brand), sqlc.narg(category),
    sqlc.narg(size_system), sqlc.narg(size_value), sqlc.narg(fit_line), sqlc.arg(swatch), sqlc.arg(formality), sqlc.arg(created_at));

-- name: ImportWantLink :exec
INSERT INTO want_links (id, want_id, url, price_minor, currency, checked_at, preview_title, has_preview_image, brand, created_at)
VALUES (sqlc.arg(id), sqlc.arg(want_id), sqlc.arg(url), sqlc.narg(price_minor), sqlc.narg(currency), sqlc.narg(checked_at),
    sqlc.narg(preview_title), sqlc.arg(has_preview_image), sqlc.narg(brand), sqlc.arg(created_at));

-- name: ImportWantLinkImage :exec
INSERT INTO want_link_images (link_id, data, content_type) VALUES (sqlc.arg(link_id), sqlc.arg(data), sqlc.arg(content_type));

-- name: ImportWantPhoto :exec
INSERT INTO want_photos (id, want_id, link_id, data, content_type) VALUES (sqlc.arg(id), sqlc.arg(want_id), sqlc.narg(link_id), sqlc.arg(data), sqlc.arg(content_type));

-- name: ImportOutfitRating :exec
INSERT INTO jobs (user_id, kind, label, status, resource_type, resource_id, result)
VALUES (app_current_user_id(), 'outfit.rate', sqlc.arg(label), 'completed', 'outfit', sqlc.arg(outfit_id), sqlc.arg(result));

-- name: RecomputeWearCounts :exec
UPDATE items i SET
    wear_count = coalesce(w.n, 0),
    wears_since_wash = LEAST(i.wears_since_wash, coalesce(w.n, 0))
FROM (SELECT it.id, (SELECT count(DISTINCT wh.worn_on) FROM wear_history wh WHERE wh.item_id = it.id)::int AS n FROM items it WHERE it.user_id = app_current_user_id()) w
WHERE i.id = w.id AND i.user_id = app_current_user_id();

-- name: WipeUserDayWeather :exec
DELETE FROM day_weather WHERE user_id = app_current_user_id();

-- name: WipeUserWeatherArchiveAttempts :exec
DELETE FROM weather_history_archive_attempts WHERE user_id = app_current_user_id();

-- name: ImportDuplicateDismissal :exec
INSERT INTO item_duplicate_dismissals (user_id, item_id, other_item_id, created_at)
VALUES (app_current_user_id(), LEAST(sqlc.arg(item_id)::uuid, sqlc.arg(other_item_id)::uuid), GREATEST(sqlc.arg(item_id)::uuid, sqlc.arg(other_item_id)::uuid), sqlc.arg(created_at))
ON CONFLICT DO NOTHING;
