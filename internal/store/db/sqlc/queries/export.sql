-- name: ExportUser :one
SELECT email, name, laundry_threshold FROM users WHERE id = app_current_user_id();

-- name: ExportSettings :many
SELECT location_name, latitude, longitude, location_timezone, builder_hide_accessories, min_fit, taste_enabled FROM user_settings;

-- name: ExportUnits :many
SELECT units FROM user_settings;

-- name: ExportItems :many
SELECT * FROM items ORDER BY created_at, id;

-- name: ExportOutfits :many
SELECT o.*, coalesce((SELECT array_agg(t.tag ORDER BY t.tag) FROM outfit_tags t WHERE t.outfit_id = o.id), '{}')::text[] AS tags
FROM outfits o
ORDER BY o.created_at, o.id;

-- name: ExportOutfitItems :many
SELECT oi.outfit_id, oi.item_id, oi.position FROM outfit_items oi
JOIN outfits o ON o.id = oi.outfit_id
WHERE o.user_id = app_current_user_id()
ORDER BY oi.outfit_id, oi.position, oi.item_id;

-- name: ExportWearHistory :many
SELECT id, item_id, worn_on, source, notes, created_at, calendar_entry_id FROM wear_history ORDER BY worn_on, created_at, id;

-- name: ExportWashEvents :many
SELECT id, item_id, washed_on, wears_before, created_at FROM wash_events WHERE user_id = app_current_user_id() ORDER BY washed_on, created_at, id;

-- name: ExportOutfitDays :many
SELECT d.id, d.worn_on, d.outfit_id, d.status, d.photo_url, d.label, d.is_main, d.created_at,
    coalesce((SELECT array_agg(di.item_id ORDER BY di.position, di.item_id) FROM outfit_day_items di WHERE di.user_id = d.user_id AND di.entry_id = d.id), '{}')::uuid[] AS item_ids,
    coalesce((SELECT array_agg(dox.occasion_id ORDER BY dox.occasion_id) FROM outfit_day_occasions dox WHERE dox.user_id = d.user_id AND dox.entry_id = d.id), '{}')::uuid[] AS occasion_ids
FROM outfit_days d
ORDER BY d.worn_on, d.created_at, d.id;

-- name: ExportItemPhotos :many
SELECT id, item_id, image_url FROM item_photos ORDER BY item_id, created_at, id;

-- name: ExportOutfitPhotos :many
SELECT id, outfit_id, image_url FROM outfit_photos ORDER BY outfit_id, created_at, id;

-- name: ExportFitPhotos :many
SELECT item_id, pose, image_key FROM item_fit_photos
ORDER BY item_id, array_position(ARRAY['front','back','side','arms_up','sitting']::text[], pose);

-- name: ExportOutfitRatings :many
SELECT DISTINCT ON (resource_id) resource_id, result FROM jobs
WHERE user_id = app_current_user_id() AND resource_type = 'outfit' AND kind = 'outfit.rate' AND status = 'completed' AND result IS NOT NULL
ORDER BY resource_id, updated_at DESC, id DESC;

-- name: ExportRepairs :many
SELECT id, item_id, kind, description, cost_minor, currency, done_by, dropped_on, due_on, done_on, created_at, updated_at
FROM item_repairs WHERE user_id = app_current_user_id() ORDER BY created_at, id;

-- name: ExportRepairPhotos :many
SELECT id, repair_id, stage, image_url FROM item_repair_photos WHERE user_id = app_current_user_id() ORDER BY repair_id, created_at, id;

-- name: ExportInsightStates :many
SELECT insight_key, rule, state, action, snooze_until, created_at, updated_at FROM insight_states WHERE user_id = app_current_user_id() ORDER BY created_at, insight_key;

-- name: ExportColourOverrides :many
SELECT swatch_a, swatch_b, verdict, created_at FROM colour_overrides WHERE user_id = app_current_user_id() ORDER BY swatch_a, swatch_b;

-- name: ExportCollections :many
SELECT id, name, description, season, target_count, created_at, updated_at FROM collections WHERE user_id = app_current_user_id() ORDER BY created_at, id;

-- name: ExportCollectionItems :many
SELECT collection_id, item_id, added_at FROM collection_items WHERE user_id = app_current_user_id() ORDER BY collection_id, added_at, item_id;

-- name: ExportWants :many
SELECT id, kind, name, notes, created_at, brand, category, size_system, size_value, fit_line, swatch, formality
FROM wants WHERE user_id = app_current_user_id() ORDER BY created_at, id;

-- name: ExportWantLinks :many
SELECT l.id, l.want_id, l.url, l.price_minor, l.currency, l.checked_at, l.created_at, l.preview_title, l.has_preview_image, l.brand
FROM want_links l JOIN wants w ON w.id = l.want_id
WHERE w.user_id = app_current_user_id()
ORDER BY l.want_id, l.position NULLS FIRST, l.created_at, l.id;

-- name: ExportWantLinkImages :many
SELECT i.link_id, i.data, i.content_type FROM want_link_images i
JOIN want_links l ON l.id = i.link_id JOIN wants w ON w.id = l.want_id
WHERE w.user_id = app_current_user_id()
ORDER BY i.link_id;

-- name: ExportWantPhotos :many
SELECT p.id, p.want_id, p.link_id, p.data, p.content_type FROM want_photos p
JOIN wants w ON w.id = p.want_id
WHERE w.user_id = app_current_user_id()
ORDER BY p.want_id, p.position, p.id;

-- name: ExportTrips :many
SELECT id, destination, depart_on, return_on, bag, shoe_cap, prompt, plan_version, latitude, longitude, wash_prompt_dismissed
FROM trips WHERE user_id = app_current_user_id() ORDER BY depart_on, id;

-- name: ExportTripItems :many
SELECT ti.trip_id, ti.item_id, ti.extra, ti.worn, ti.packed, ti.laundry_ignored FROM trip_items ti
JOIN trips t ON t.id = ti.trip_id WHERE t.user_id = app_current_user_id()
ORDER BY ti.trip_id, ti.item_id;

-- name: ExportTripLooks :many
SELECT tl.trip_id, tl.look_date, tl.title,
    coalesce((SELECT array_agg(li.item_id ORDER BY li.item_id) FROM trip_look_items li WHERE li.trip_id = tl.trip_id AND li.look_date = tl.look_date), '{}')::uuid[] AS item_ids
FROM trip_looks tl JOIN trips t ON t.id = tl.trip_id WHERE t.user_id = app_current_user_id()
ORDER BY tl.trip_id, tl.look_date;

-- name: ExportTripDayDrafts :many
SELECT d.trip_id, d.day, d.outfit_id FROM trip_day_drafts d
JOIN trips t ON t.id = d.trip_id WHERE t.user_id = app_current_user_id()
ORDER BY d.trip_id, d.day;

-- name: ExportFitGuides :many
SELECT id, category, item_id, kind, url, image_key, title, content, created_at FROM fit_guides WHERE user_id = app_current_user_id() ORDER BY created_at, id;

-- name: ExportFitRules :many
SELECT id, category, position, name, rule, guide_id, created_at FROM fit_rules WHERE user_id = app_current_user_id() ORDER BY category, position, id;

-- name: ExportFitChecks :many
SELECT id, item_id, status, level, verdict, tip, findings, rules, created_at, finished_at, saved_level
FROM item_fit_checks WHERE user_id = app_current_user_id() AND status = 'saved' ORDER BY created_at, id;

-- name: ExportFitEvents :many
SELECT id, item_id, level, set_by, check_id, created_at FROM item_fit_events WHERE user_id = app_current_user_id() ORDER BY created_at, id;

-- name: ExportDuplicateDismissals :many
SELECT item_id, other_item_id, created_at FROM item_duplicate_dismissals WHERE user_id = app_current_user_id() ORDER BY created_at, item_id, other_item_id;
