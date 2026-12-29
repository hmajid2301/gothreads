-- name: CreateItem :one
INSERT INTO items (
    user_id, name, description, category, brand, color, size_system, size_value, size_extra, size_fit, size_fit_note, image_url, price_minor, currency, source_url,
    accessory_type, outerwear_type, materials, washing_details, care_instructions, laundry_threshold, outdoor_layer, seasons, is_draft, color_swatch, group_id, formality, pattern, retailer, acquired_on,
    image_luminance, image_luminance_checked_at
) VALUES (
    $1, $2, $3, $4, $5, $6,
    sqlc.narg(size_system), sqlc.narg(size_value), sqlc.arg(size_extra), sqlc.narg(size_fit), sqlc.narg(size_fit_note),
    $7, $8, $9, $10,
    sqlc.narg(accessory_type), sqlc.narg(outerwear_type), sqlc.arg(materials), sqlc.narg(washing_details), COALESCE(sqlc.narg(care_instructions)::jsonb, '[]'::jsonb), sqlc.narg(laundry_threshold), sqlc.narg(outdoor_layer),
    sqlc.arg(seasons)::text[], sqlc.arg(is_draft), sqlc.narg(color_swatch), sqlc.narg(group_id), sqlc.narg(formality), sqlc.narg(pattern), sqlc.narg(retailer), sqlc.narg(acquired_on),
    sqlc.narg(image_luminance)::real, CASE WHEN sqlc.arg(image_luminance_checked)::bool THEN clock_timestamp() END
)
RETURNING *;

-- name: ListCopies :many
SELECT sqlc.embed(i), COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited,
    (SELECT MAX(w.worn_on) FROM wear_history w WHERE w.item_id = i.id)::date AS last_worn_on
FROM items i
JOIN users u ON u.id = i.user_id
WHERE i.group_id IS NOT NULL AND i.group_id = sqlc.arg(group_id)::uuid
ORDER BY i.created_at ASC, i.id;

-- name: SetItemGroup :one
UPDATE items SET group_id = sqlc.narg(group_id), updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: LockItemGroup :exec
SELECT pg_advisory_xact_lock(hashtextextended(app_current_user_id()::text || ':item_group:' || sqlc.arg(group_id)::uuid::text, 0));

-- name: CountActiveCopies :one
SELECT count(*)::int FROM items WHERE COALESCE(group_id, id) = sqlc.arg(group_id)::uuid AND archived_at IS NULL;

-- name: GetItemGroupKey :one
SELECT COALESCE(group_id, id)::uuid AS group_key, (group_id IS NULL)::bool AS ungrouped
FROM items
WHERE id = sqlc.arg(id)::uuid
FOR NO KEY UPDATE;

-- name: ArchiveCopies :execrows
UPDATE items SET archived_at = NOW(), left_on = sqlc.arg(left_on)::date, updated_at = NOW()
WHERE group_id = sqlc.arg(group_id)::uuid AND id = ANY(sqlc.arg(ids)::uuid[]) AND archived_at IS NULL;

-- name: ListGroupKeys :many
SELECT id, COALESCE(group_id, id)::uuid AS group_key, category
FROM items
WHERE id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY id;

-- name: LockGroupKeys :many
SELECT id, COALESCE(group_id, id)::uuid AS group_key, category
FROM items
WHERE id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY id
FOR NO KEY UPDATE;

-- name: MergeItemGroups :many
UPDATE items SET group_id = sqlc.arg(target)::uuid, updated_at = NOW()
WHERE COALESCE(group_id, id) = ANY(sqlc.arg(keys)::uuid[])
RETURNING id, category, (archived_at IS NOT NULL)::bool AS archived;

-- name: RenameItemGroup :exec
UPDATE items SET name = sqlc.arg(name), updated_at = NOW()
WHERE group_id = sqlc.arg(group_id)::uuid;

-- name: PublishItemWithCopies :many
UPDATE items SET is_draft = FALSE, updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
   OR (is_draft AND group_id = (SELECT q.group_id FROM items q WHERE q.id = sqlc.arg(id)::uuid))
RETURNING id;

-- name: GetItem :one
SELECT sqlc.embed(i), COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited,
    (SELECT MAX(w.worn_on) FROM wear_history w WHERE w.item_id = i.id)::date AS last_worn_on
FROM items i
JOIN users u ON u.id = i.user_id
WHERE i.id = $1;

-- name: ListItems :many
SELECT sqlc.embed(i), COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited,
    (SELECT MAX(w.worn_on) FROM wear_history w WHERE w.item_id = i.id)::date AS last_worn_on
FROM items i
JOIN users u ON u.id = i.user_id
WHERE (i.archived_at IS NOT NULL) = sqlc.arg(archived)::boolean
ORDER BY array_position(ARRAY['Tops','Bottoms','Shoes','Outerwear','Accessories','Dresses']::text[], i.category) NULLS LAST, i.category, i.created_at DESC, i.id;

-- name: CountWardrobeFacets :many
WITH active AS (
    SELECT i.*, coalesce(i.group_id, i.id) AS k FROM items i WHERE i.archived_at IS NULL
), facts AS (
    SELECT 'category' AS facet, a.category AS value, a.k FROM active a
    UNION ALL
    SELECT 'color_swatch', a.color_swatch, a.k FROM active a WHERE a.color_swatch IS NOT NULL
    UNION ALL
    SELECT 'brand', btrim(a.brand), a.k FROM active a WHERE btrim(a.brand) <> ''
    UNION ALL
    SELECT 'material', btrim(m.name), a.k FROM active a, jsonb_to_recordset(a.materials) AS m(name text) WHERE btrim(m.name) <> ''
    UNION ALL
    SELECT 'size', a.size_system || ':' || a.size_value, a.k FROM active a WHERE a.size_system IS NOT NULL AND a.size_value IS NOT NULL
    UNION ALL
    SELECT 'size', e.system || ':' || e.value, a.k FROM active a, jsonb_to_recordset(a.size_extra) AS e(system text, value text)
    UNION ALL
    SELECT 'season', s.season, a.k FROM active a, unnest(a.seasons) AS s(season)
    UNION ALL
    SELECT 'formality', coalesce(a.formality, 'none'), a.k FROM active a
    UNION ALL
    SELECT 'pattern', coalesce(a.pattern, 'none'), a.k FROM active a
    UNION ALL
    SELECT 'collection', ci.collection_id::text, a.k FROM active a JOIN collection_items ci ON ci.item_id = a.id
    UNION ALL
    SELECT 'is', 'favourite', a.k FROM active a WHERE a.favourite
    UNION ALL
    SELECT 'is', 'in_wash', a.k FROM active a WHERE a.in_wash
    UNION ALL
    SELECT 'is', 'at_repair', a.k FROM active a WHERE a.at_repair
    UNION ALL
    SELECT 'is', 'draft', a.k FROM active a WHERE a.is_draft
    UNION ALL
    SELECT 'fit', CASE WHEN a.fit_level >= 4 THEN 'good' WHEN a.fit_level <= 2 THEN 'poor' ELSE 'unset' END, a.k
    FROM active a WHERE a.fit_level IS NULL OR a.fit_level >= 4 OR a.fit_level <= 2
    UNION ALL
    SELECT 'archived', 'archived', coalesce(i.group_id, i.id) FROM items i WHERE i.archived_at IS NOT NULL
)
SELECT f.facet::text AS facet, min(f.value COLLATE "C")::text AS value, count(DISTINCT f.k)::int AS n
FROM facts f
GROUP BY f.facet, CASE WHEN f.facet IN ('brand', 'material') THEN lower(f.value) ELSE f.value END
ORDER BY 1, 2;

-- name: SearchItems :many
SELECT sqlc.embed(i), COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited,
    (SELECT MAX(w.worn_on) FROM wear_history w WHERE w.item_id = i.id)::date AS last_worn_on
FROM items i
JOIN users u ON u.id = i.user_id,
LATERAL (
    SELECT item_search_document(i) AS document, item_search_text(i) AS haystack
) s,
LATERAL (
    SELECT
        count(*) FILTER (WHERE NOT m.matched) AS misses,
        coalesce(sum(m.score), 0) AS score
    FROM unnest(sqlc.arg(terms)::text[]) AS t(term),
    LATERAL (
        SELECT to_tsquery('english', t.term || ':*') AS tsq
    ) q,
    LATERAL (
        SELECT
            numnode(q.tsq) = 0
            OR s.document @@ q.tsq
            OR strpos(s.haystack, t.term) > 0
            OR (char_length(t.term) >= 4 AND word_similarity(t.term, s.haystack) >= 0.45) AS matched,
            CASE WHEN numnode(q.tsq) = 0 THEN 0 ELSE ts_rank(s.document, q.tsq) END
            + CASE WHEN char_length(t.term) >= 4 THEN word_similarity(t.term, s.haystack) * 0.1 ELSE 0 END AS score
    ) m
) hit
WHERE (i.archived_at IS NOT NULL) = sqlc.arg(archived)::boolean
  AND hit.misses = 0
  AND (sqlc.narg(category)::text IS NULL OR i.category = sqlc.narg(category))
  AND (sqlc.narg(brand)::text IS NULL OR lower(i.brand) = lower(sqlc.narg(brand)))
  AND (sqlc.narg(color)::text IS NULL OR lower(i.color) = lower(sqlc.narg(color)))
  AND (sqlc.narg(color_swatch)::text IS NULL OR i.color_swatch = sqlc.narg(color_swatch))
  AND (sqlc.narg(formality)::text IS NULL OR (sqlc.narg(formality) = 'none' AND i.formality IS NULL) OR i.formality = sqlc.narg(formality))
  AND (sqlc.narg(pattern)::text IS NULL OR (sqlc.narg(pattern) = 'none' AND i.pattern IS NULL) OR i.pattern = sqlc.narg(pattern))
  AND (sqlc.narg(material)::text IS NULL OR EXISTS (
    SELECT 1 FROM jsonb_to_recordset(i.materials) AS m(name text) WHERE lower(btrim(m.name)) = lower(sqlc.narg(material))
  ))
  AND (sqlc.narg(size_system)::text IS NULL OR (i.size_system = sqlc.narg(size_system) AND i.size_value = sqlc.narg(size_value)) OR i.size_extra @> jsonb_build_array(jsonb_build_object('system', sqlc.narg(size_system)::text, 'value', sqlc.narg(size_value)::text)))
  AND (NOT sqlc.arg(favourite)::boolean OR i.favourite)
  AND (sqlc.narg(season)::text IS NULL OR sqlc.narg(season)::text = ANY(i.seasons))
  AND (NOT sqlc.arg(drafts_only)::boolean OR i.is_draft)
  AND (NOT sqlc.arg(in_wash)::boolean OR i.in_wash)
  AND (NOT sqlc.arg(at_repair)::boolean OR i.at_repair)
  AND (NOT sqlc.arg(missing_size)::boolean OR (i.size_value IS NULL AND jsonb_array_length(i.size_extra) = 0))
  AND (NOT sqlc.arg(missing_photo)::boolean OR (NULLIF(i.image_url, '') IS NULL AND NOT EXISTS (SELECT 1 FROM item_photos p WHERE p.item_id = i.id)))
  AND (NOT sqlc.arg(missing_materials)::boolean OR jsonb_array_length(i.materials) = 0)
  AND (sqlc.narg(collection_id)::uuid IS NULL OR EXISTS (SELECT 1 FROM collection_items ci WHERE ci.collection_id = sqlc.narg(collection_id)::uuid AND ci.item_id = i.id))
  AND (sqlc.narg(destination)::text IS NULL OR (sqlc.narg(destination) = 'none' AND i.archive_destination IS NULL) OR i.archive_destination = sqlc.narg(destination))
  AND (
    sqlc.narg(fit)::text IS NULL
    OR (sqlc.narg(fit)::text = 'good' AND i.fit_level >= 4)
    OR (sqlc.narg(fit)::text = 'poor' AND i.fit_level <= 2)
    OR (sqlc.narg(fit)::text = 'unset' AND i.fit_level IS NULL)
  )
ORDER BY hit.score DESC, i.created_at DESC;

-- name: CountArchivedByDestination :many
SELECT COALESCE(archive_destination, 'none')::text AS destination, count(*)::int AS count
FROM items
WHERE archived_at IS NOT NULL
GROUP BY archive_destination;

-- name: ListItemFilterValues :many
SELECT v.facet::text AS facet, min(v.value COLLATE "C")::text AS value
FROM (
    SELECT 'brand' AS facet, btrim(brand) AS value FROM items WHERE archived_at IS NULL
    UNION ALL
    SELECT 'color_swatch', color_swatch FROM items WHERE archived_at IS NULL AND color_swatch IS NOT NULL
    UNION ALL
    SELECT 'pattern', pattern FROM items WHERE archived_at IS NULL AND pattern IS NOT NULL AND pattern <> 'none'
    UNION ALL
    SELECT 'material', btrim(m.name) FROM items, jsonb_to_recordset(items.materials) AS m(name text) WHERE archived_at IS NULL
    UNION ALL
    SELECT 'size', size_system || ':' || size_value FROM items WHERE archived_at IS NULL AND size_system IS NOT NULL AND size_value IS NOT NULL
    UNION ALL
    SELECT 'size', e.system || ':' || e.value FROM items, jsonb_to_recordset(items.size_extra) AS e(system text, value text) WHERE archived_at IS NULL
) v
WHERE v.value <> ''
GROUP BY v.facet, CASE WHEN v.facet = 'size' THEN v.value ELSE lower(v.value) END
ORDER BY v.facet, CASE WHEN v.facet = 'size' THEN v.value ELSE lower(v.value) END;

-- name: ListMaterialNames :many
SELECT min(m.name COLLATE "C")::text AS name
FROM items, jsonb_to_recordset(items.materials) AS m(name text)
WHERE btrim(m.name) <> ''
GROUP BY lower(m.name)
ORDER BY lower(m.name);

-- name: ListRetailers :many
SELECT min(btrim(retailer) COLLATE "C")::text AS retailer
FROM items
WHERE btrim(retailer) <> ''
GROUP BY lower(btrim(retailer))
ORDER BY lower(btrim(retailer));

-- name: UpdateItem :one
UPDATE items
SET
    name = $2,
    description = $3,
    category = $4,
    brand = $5,
    color = $6,
    size_system = sqlc.narg(size_system),
    size_value = sqlc.narg(size_value),
    size_extra = sqlc.arg(size_extra),
    size_fit = sqlc.narg(size_fit),
    size_fit_note = sqlc.narg(size_fit_note),
    image_url = COALESCE($7, image_url),
    price_minor = $8,
    currency = $9,
    source_url = $10,
    retailer = sqlc.narg(retailer),
    accessory_type = sqlc.narg(accessory_type),
    outerwear_type = sqlc.narg(outerwear_type),
    color_swatch = sqlc.narg(color_swatch),
    cover_colour_checked_url = CASE
        WHEN sqlc.narg(color_swatch)::text IS NULL AND NULLIF(color_swatch, '') IS NOT NULL THEN image_url
        ELSE cover_colour_checked_url
    END,
    formality = sqlc.narg(formality),
    pattern = sqlc.narg(pattern),
    materials = sqlc.arg(materials),
    care_ai = CASE WHEN materials = sqlc.arg(materials)::jsonb THEN care_ai END,
    washing_details = sqlc.narg(washing_details),
    care_instructions = COALESCE(sqlc.narg(care_instructions)::jsonb, care_instructions),
    acquired_on = sqlc.narg(acquired_on),
    laundry_threshold = sqlc.narg(laundry_threshold),
    outdoor_layer = sqlc.narg(outdoor_layer),
    seasons = sqlc.arg(seasons)::text[],
    is_draft = false,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: SetItemImage :one
UPDATE items i
SET image_url = sqlc.arg(image_url)::text, updated_at = NOW()
FROM items old
WHERE i.id = sqlc.arg(id)::uuid AND old.id = i.id
RETURNING old.image_url AS old_image_url;

-- name: SetItemCareAI :execrows
UPDATE items SET care_ai = sqlc.narg(care_ai), updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid;

-- name: SetItemFavourite :one
UPDATE items SET favourite = sqlc.arg(favourite)::boolean, updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: SetItemArchived :one
UPDATE items
SET archived_at = CASE WHEN sqlc.arg(archived)::boolean THEN COALESCE(archived_at, NOW()) END,
    archived_note = CASE WHEN sqlc.arg(archived)::boolean THEN sqlc.narg(note) ELSE NULL END,
    archive_destination = CASE WHEN sqlc.arg(archived)::boolean THEN sqlc.narg(destination) ELSE NULL END,
    archive_why = CASE WHEN sqlc.arg(archived)::boolean THEN sqlc.narg(why) ELSE NULL END,
    archive_amount_minor = CASE WHEN sqlc.arg(archived)::boolean THEN sqlc.narg(amount_minor)::bigint ELSE NULL END,
    archive_currency = CASE WHEN sqlc.arg(archived)::boolean THEN sqlc.narg(currency) ELSE NULL END,
    left_on = CASE WHEN sqlc.arg(archived)::boolean THEN COALESCE(sqlc.narg(left_on)::date, left_on) ELSE NULL END,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: DeleteItem :exec
DELETE FROM items
WHERE id = $1;

-- name: SetItemDraft :one
UPDATE items SET is_draft = sqlc.arg(is_draft)::boolean, updated_at = now()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: ListDraftItems :many
SELECT * FROM items
WHERE is_draft AND archived_at IS NULL
ORDER BY created_at DESC, id
LIMIT sqlc.arg(row_limit)::int;

-- name: BulkSetItemFavourite :execrows
UPDATE items SET favourite = sqlc.arg(favourite)::boolean, updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: BulkArchiveItems :many
UPDATE items
SET archived_at = NOW(),
    archive_destination = sqlc.narg(destination),
    archive_why = sqlc.narg(why),
    left_on = sqlc.arg(left_on)::date,
    updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND archived_at IS NULL
RETURNING id;

-- name: BulkUnarchiveItems :execrows
UPDATE items
SET archived_at = NULL, archived_note = NULL, archive_destination = NULL, archive_why = NULL,
    archive_amount_minor = NULL, archive_currency = NULL, left_on = NULL, updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: BulkMarkItemsWashed :execrows
WITH prior AS (
    SELECT id, user_id, wears_since_wash FROM items
    WHERE id = ANY(sqlc.arg(ids)::uuid[])
    -- Match the UUID lock order of trip draft apply.
    ORDER BY id FOR NO KEY UPDATE
), logged AS (
    INSERT INTO wash_events (user_id, item_id, washed_on, wears_before)
    SELECT user_id, id, sqlc.arg(washed_on)::date, wears_since_wash FROM prior
)
UPDATE items i SET wears_since_wash = 0, in_wash = false, in_wash_since = NULL, updated_at = NOW()
FROM prior
WHERE i.id = prior.id;

-- name: BulkSetItemsInWash :execrows
UPDATE items SET in_wash = true, in_wash_since = coalesce(in_wash_since, NOW()), updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: SetItemInWash :one
UPDATE items
SET in_wash = sqlc.arg(in_wash)::boolean,
    in_wash_since = CASE WHEN sqlc.arg(in_wash)::boolean THEN coalesce(in_wash_since, NOW()) END,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: BulkAddItemSeasons :execrows
UPDATE items
SET seasons = ARRAY(
        SELECT s FROM unnest(ARRAY['spring', 'summer', 'autumn', 'winter']) WITH ORDINALITY AS c(s, n)
        WHERE s = ANY(items.seasons || sqlc.arg(seasons)::text[]) ORDER BY n
    ),
    updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: BulkRemoveItemSeasons :execrows
UPDATE items
SET seasons = ARRAY(SELECT s FROM unnest(items.seasons) AS s WHERE NOT s = ANY(sqlc.arg(seasons)::text[])),
    updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: BulkSetItemCategory :execrows
UPDATE items
SET category = sqlc.arg(category)::text,
    accessory_type = CASE WHEN sqlc.arg(category)::text = 'Accessories' THEN accessory_type END,
    outerwear_type = CASE WHEN sqlc.arg(category)::text = 'Outerwear' THEN outerwear_type END,
    size_system = CASE WHEN size_system = ANY(sqlc.arg(systems)::text[]) THEN size_system END,
    size_value = CASE WHEN size_system = ANY(sqlc.arg(systems)::text[]) THEN size_value END,
    size_fit = CASE WHEN size_system = ANY(sqlc.arg(systems)::text[]) THEN size_fit END,
    size_fit_note = CASE WHEN size_system = ANY(sqlc.arg(systems)::text[]) THEN size_fit_note END,
    size_extra = CASE WHEN size_system = ANY(sqlc.arg(systems)::text[]) THEN COALESCE(
        (SELECT jsonb_agg(e) FROM jsonb_array_elements(size_extra) e WHERE e->>'system' = ANY(sqlc.arg(systems)::text[])),
        '[]'::jsonb
    ) ELSE '[]'::jsonb END,
    updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: BulkSetItemFormality :execrows
UPDATE items SET formality = sqlc.narg(formality), updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: BulkSetItemPattern :execrows
UPDATE items SET pattern = sqlc.narg(pattern), updated_at = NOW()
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: SetItemFormality :one
UPDATE items SET formality = sqlc.narg(formality), updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: SetItemPattern :one
UPDATE items SET pattern = sqlc.narg(pattern), updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: ListItemsMissingFormality :many
SELECT id, name, category, accessory_type, outerwear_type, brand, materials, description, image_url
FROM items
WHERE archived_at IS NULL AND formality IS NULL AND formality_reviewed_at IS NULL
ORDER BY created_at DESC, id
LIMIT sqlc.arg(lim)::int;

-- name: CountItemsMissingFormality :one
SELECT count(*)::int AS missing FROM items
WHERE archived_at IS NULL AND formality IS NULL AND formality_reviewed_at IS NULL;

-- name: ListItemsMissingFormalityByIDs :many
SELECT * FROM items
WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND archived_at IS NULL AND formality IS NULL AND formality_reviewed_at IS NULL;

-- name: ReviewItemFormality :one
WITH prev AS (
    SELECT id, formality FROM items WHERE id = sqlc.arg(id)::uuid AND archived_at IS NULL FOR UPDATE
)
UPDATE items i SET
    formality = COALESCE(prev.formality, sqlc.narg(formality)),
    formality_reviewed_at = NOW(),
    updated_at = NOW()
FROM prev
WHERE i.id = prev.id
RETURNING (prev.formality IS NULL AND sqlc.narg(formality)::text IS NOT NULL)::boolean AS set_now;

-- name: BulkDeleteItems :execrows
DELETE FROM items WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: SetCoverPhotoSwatch :execrows
UPDATE items
SET color_swatch = NULLIF(sqlc.arg(swatch)::text, ''), cover_colour_checked_url = image_url
WHERE id = sqlc.arg(item_id) AND user_id = app_current_user_id()
    AND image_url = sqlc.arg(image_url)::text AND NULLIF(color_swatch, '') IS NULL
    AND cover_colour_checked_url IS DISTINCT FROM image_url;

-- name: SetItemImageLuminance :execrows
UPDATE items SET image_luminance = sqlc.narg(luminance)::real, image_luminance_checked_at = clock_timestamp()
WHERE id = sqlc.arg(id)::uuid AND image_url = sqlc.arg(image_url);
