-- name: CreateOutfit :one
WITH created AS (
    INSERT INTO outfits (user_id, name, description, seasons, is_draft, saved)
    VALUES (@user_id, @name, @description, @seasons::text[], @is_draft::boolean, NOT @unsaved::boolean)
    RETURNING *
), tagged AS (
    INSERT INTO outfit_tags (user_id, outfit_id, tag)
    SELECT created.user_id, created.id, t.tag
    FROM created, unnest(@tags::text[]) AS t(tag)
), added AS (
    INSERT INTO outfit_items (outfit_id, item_id, position)
    SELECT created.id, selected.item_id, selected.position
    FROM created
    CROSS JOIN (
        SELECT item_id, (max(ord) - 1)::int AS position
        FROM unnest(@item_ids::uuid[]) WITH ORDINALITY AS t(item_id, ord)
        GROUP BY item_id
    ) selected
)
SELECT * FROM created;

-- name: FindOutfitWithItems :one
WITH wanted AS (
    SELECT ARRAY(SELECT DISTINCT id FROM unnest(@item_ids::uuid[]) AS t(id) ORDER BY id) AS ids
)
SELECT o.*
FROM outfits o CROSS JOIN wanted w
WHERE o.user_id = @user_id AND NOT o.is_draft AND o.id <> @exclude_id::uuid
  AND (o.saved OR @include_unsaved::boolean)
  AND cardinality(w.ids) > 0
  AND w.ids = ARRAY(SELECT oi.item_id FROM outfit_items oi WHERE oi.outfit_id = o.id ORDER BY oi.item_id)
  AND NOT EXISTS (
      SELECT 1 FROM outfit_items oi JOIN items i ON i.id = oi.item_id
      WHERE oi.outfit_id = o.id AND i.archived_at IS NOT NULL
  )
ORDER BY o.saved DESC,
         (SELECT max(d.worn_on) FROM outfit_days d WHERE d.outfit_id = o.id AND d.status = 'worn') DESC NULLS LAST,
         o.created_at DESC, o.id DESC
LIMIT 1;

-- name: ListOutfits :many
SELECT * FROM outfits
WHERE NOT is_draft
  AND (sqlc.narg(saved)::boolean IS NULL OR saved = sqlc.narg(saved)::boolean)
  AND (sqlc.narg(tags)::text[] IS NULL
    OR EXISTS (SELECT 1 FROM outfit_tags t WHERE t.outfit_id = outfits.id AND t.tag = ANY(sqlc.narg(tags)::text[])))
  AND (NOT sqlc.arg(favourite)::boolean OR favourite)
  AND (sqlc.narg(season)::text IS NULL OR sqlc.narg(season)::text = ANY(seasons))
  AND (sqlc.narg(collection_id)::uuid IS NULL OR (
    EXISTS (SELECT 1 FROM outfit_items oi JOIN items i ON i.id = oi.item_id
            WHERE oi.outfit_id = outfits.id AND i.category <> 'Accessories')
    AND NOT EXISTS (
        SELECT 1 FROM outfit_items oi JOIN items i ON i.id = oi.item_id
        WHERE oi.outfit_id = outfits.id AND i.category <> 'Accessories'
          AND NOT EXISTS (SELECT 1 FROM collection_items ci WHERE ci.collection_id = sqlc.narg(collection_id)::uuid AND ci.item_id = i.id)
    )
  ))
ORDER BY created_at DESC;

-- name: ListOutfitCollections :many
SELECT o.id AS outfit_id, c.id AS collection_id
FROM outfits o
JOIN collections c ON c.user_id = o.user_id
WHERE NOT o.is_draft AND o.saved
  AND EXISTS (SELECT 1 FROM outfit_items oi JOIN items i ON i.id = oi.item_id
              WHERE oi.outfit_id = o.id AND i.category <> 'Accessories')
  AND NOT EXISTS (
      SELECT 1 FROM outfit_items oi JOIN items i ON i.id = oi.item_id
      WHERE oi.outfit_id = o.id AND i.category <> 'Accessories'
        AND NOT EXISTS (SELECT 1 FROM collection_items ci WHERE ci.collection_id = c.id AND ci.item_id = i.id)
  )
ORDER BY o.id, c.id;

-- name: ListSuggestionLooks :many
SELECT o.name, ARRAY(
    SELECT oi.item_id FROM outfit_items oi WHERE oi.outfit_id = o.id ORDER BY oi.position, oi.item_id
)::uuid[] AS item_ids
FROM outfits o
WHERE o.user_id = sqlc.arg(owner)::uuid AND NOT o.is_draft AND o.saved
  AND EXISTS (SELECT 1 FROM outfit_items oi WHERE oi.outfit_id = o.id)
  AND NOT EXISTS (
    SELECT 1 FROM outfit_items oi
    WHERE oi.outfit_id = o.id AND NOT (oi.item_id = ANY(sqlc.arg(allowed_item_ids)::uuid[]))
  )
ORDER BY (sqlc.arg(season)::text = '' OR COALESCE(cardinality(o.seasons), 0) = 0 OR sqlc.arg(season)::text = ANY(o.seasons)) DESC,
         EXISTS (SELECT 1 FROM outfit_tags t WHERE t.outfit_id = o.id AND t.tag = ANY(sqlc.arg(tags)::text[])) DESC,
         o.id
LIMIT 5;

-- name: HasOutfits :one
SELECT EXISTS (SELECT 1 FROM outfits WHERE NOT is_draft AND saved);

-- name: ListOutfitsForItem :many
SELECT o.*
FROM outfits o
JOIN outfit_items oi ON oi.outfit_id = o.id
JOIN items self ON self.id = oi.item_id
WHERE oi.item_id = $1
  AND NOT o.is_draft AND o.saved
  AND (
    self.archived_at IS NOT NULL
    OR NOT EXISTS (
      SELECT 1 FROM outfit_items other
      JOIN items i ON i.id = other.item_id
      WHERE other.outfit_id = o.id AND i.archived_at IS NOT NULL
    )
  )
ORDER BY o.created_at DESC;

-- name: SetOutfitFavourite :one
UPDATE outfits SET favourite = sqlc.arg(favourite)::boolean, updated_at = now()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: SetOutfitManualRating :execrows
UPDATE outfits SET manual_rating = sqlc.narg(score)::smallint
WHERE id = sqlc.arg(outfit_id)::uuid AND user_id = sqlc.arg(owner)::uuid AND NOT is_draft;

-- name: GetOutfit :one
SELECT * FROM outfits WHERE id = $1;

-- name: DeleteOutfit :execrows
DELETE FROM outfits WHERE id = $1;

-- name: DeleteUnwornOutfit :execrows
DELETE FROM outfits o
WHERE o.id = $1
  AND NOT EXISTS (SELECT 1 FROM outfit_days d WHERE d.outfit_id = o.id AND d.status = 'worn');

-- name: OutfitHasWornDays :one
SELECT EXISTS (SELECT 1 FROM outfit_days d WHERE d.outfit_id = $1 AND d.status = 'worn');

-- name: SaveOutfit :one
UPDATE outfits SET saved = true, name = sqlc.arg(name)::text, updated_at = now()
WHERE id = sqlc.arg(id)::uuid AND NOT is_draft
RETURNING *;

-- name: UnsaveOutfit :one
UPDATE outfits o SET saved = false, updated_at = now()
WHERE o.id = sqlc.arg(id)::uuid AND NOT o.is_draft
  AND EXISTS (SELECT 1 FROM outfit_days d WHERE d.outfit_id = o.id AND d.status = 'worn')
RETURNING *;

-- name: ListUnsavedOutfitDays :many
SELECT d.outfit_id, d.worn_on, d.status
FROM outfit_days d JOIN outfits o ON o.id = d.outfit_id
WHERE NOT o.saved AND NOT o.is_draft
ORDER BY d.worn_on DESC, d.id;

-- name: AddItemToOutfit :exec
INSERT INTO outfit_items (outfit_id, item_id, position)
VALUES ($1, $2, $3)
ON CONFLICT (outfit_id, item_id) DO UPDATE SET position = EXCLUDED.position;

-- name: AppendItemToOutfit :execrows
WITH target AS (
    SELECT id FROM outfits WHERE id = @outfit_id
    FOR NO KEY UPDATE
)
INSERT INTO outfit_items (outfit_id, item_id, position)
SELECT t.id, @item_id, COALESCE((SELECT MAX(oi.position) + 1 FROM outfit_items oi WHERE oi.outfit_id = t.id), 0)
FROM target t
ON CONFLICT (outfit_id, item_id) DO UPDATE SET position = outfit_items.position;

-- name: OutfitExists :one
SELECT EXISTS (SELECT 1 FROM outfits WHERE id = $1);

-- name: LockOutfitDraft :one
SELECT id FROM outfits WHERE id = $1 AND is_draft FOR NO KEY UPDATE;

-- name: GetOutfitItems :many
SELECT sqlc.embed(i), COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited,
    (SELECT MAX(w.worn_on) FROM wear_history w WHERE w.item_id = i.id)::date AS last_worn_on
FROM items i
JOIN outfit_items oi ON i.id = oi.item_id
JOIN users u ON u.id = i.user_id
WHERE oi.outfit_id = $1
ORDER BY oi.position ASC, i.id ASC;

-- name: ListBuilderGopherItems :many
SELECT i.id, i.name, i.category, i.color, i.color_swatch, i.pattern, i.outerwear_type, i.accessory_type
FROM unnest(@item_ids::uuid[]) WITH ORDINALITY AS picked(id, position)
JOIN items i ON i.id = picked.id
WHERE i.user_id = @user_id
ORDER BY picked.position;

-- name: ListOutfitItemsByOutfit :many
SELECT oi.outfit_id, sqlc.embed(i), COALESCE(i.laundry_threshold, (SELECT c.threshold FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category), u.laundry_threshold)::int AS laundry_threshold,
    (i.laundry_threshold IS NULL AND NOT EXISTS (SELECT 1 FROM category_laundry_thresholds c WHERE c.user_id = i.user_id AND c.category = i.category))::bool AS laundry_inherited,
    (SELECT MAX(w.worn_on) FROM wear_history w WHERE w.item_id = i.id)::date AS last_worn_on
FROM items i
JOIN outfit_items oi ON i.id = oi.item_id
JOIN users u ON u.id = i.user_id
WHERE oi.outfit_id = ANY(@outfit_ids::uuid[])
ORDER BY oi.outfit_id, oi.position ASC, i.id ASC;

-- name: UpdateOutfit :one
WITH updated AS (
    UPDATE outfits
    SET name = @name, description = @description, seasons = @seasons::text[], is_draft = is_draft AND NOT @publish::boolean, updated_at = now()
    WHERE id = @id AND (NOT @only_draft::boolean OR is_draft)
    RETURNING *
), removed AS (
    DELETE FROM outfit_items oi
    USING updated
    WHERE oi.outfit_id = updated.id
      AND (NOT (oi.item_id = ANY(@item_ids::uuid[])) OR (@only_draft::boolean AND @item_ids::uuid[] IS NULL))
), added AS (
    INSERT INTO outfit_items (outfit_id, item_id, position)
    SELECT updated.id, unnest(@item_ids::uuid[]), unnest(@positions::int[])
    FROM updated
    ON CONFLICT (outfit_id, item_id) DO UPDATE SET position = EXCLUDED.position
), untagged AS (
    DELETE FROM outfit_tags ot
    USING updated
    WHERE ot.outfit_id = updated.id AND ot.tag <> ALL(@tags::text[])
), tagged AS (
    INSERT INTO outfit_tags (user_id, outfit_id, tag)
    SELECT updated.user_id, updated.id, t.tag
    FROM updated, unnest(@tags::text[]) AS t(tag)
    ON CONFLICT (outfit_id, tag) DO NOTHING
)
SELECT * FROM updated;

-- name: GetOutfitWearStats :one
SELECT COUNT(*)::int AS worn_count, MAX(worn_on)::date AS last_worn
FROM outfit_days
WHERE outfit_id = @outfit_id AND status = 'worn';

-- name: ListOutfitWornDates :many
SELECT worn_on
FROM outfit_days
WHERE outfit_id = @outfit_id AND status = 'worn'
ORDER BY worn_on DESC;

-- name: ListOutfitWearStats :many
SELECT outfit_id, COUNT(*)::int AS worn_count, MAX(worn_on)::date AS last_worn
FROM outfit_days
WHERE status = 'worn'
GROUP BY outfit_id;

-- name: ListOutfitTags :many
SELECT outfit_id, tag FROM outfit_tags
WHERE outfit_id = ANY(@outfit_ids::uuid[])
ORDER BY outfit_id, tag;

-- name: ListTagCounts :many
SELECT tag, COUNT(*)::int AS n FROM outfit_tags
GROUP BY tag
ORDER BY n DESC, tag;

-- name: SetOutfitDraft :one
UPDATE outfits SET is_draft = sqlc.arg(is_draft)::boolean, updated_at = now()
WHERE id = sqlc.arg(id)::uuid
RETURNING *;

-- name: ListDraftOutfits :many
SELECT * FROM outfits
WHERE is_draft
  AND NOT EXISTS (SELECT 1 FROM trip_day_drafts d WHERE d.outfit_id = outfits.id)
ORDER BY updated_at DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: DeleteOutfitDraft :execrows
DELETE FROM outfits WHERE id = $1 AND is_draft;

-- name: SearchOutfits :many
SELECT o.*
FROM outfits o,
LATERAL (
    SELECT lower(concat_ws(' ', o.name, o.description,
        (SELECT string_agg(t.tag, ' ') FROM outfit_tags t WHERE t.outfit_id = o.id))) AS haystack
) s
WHERE NOT o.is_draft AND o.saved
  AND cardinality(sqlc.arg(terms)::text[]) > 0
  AND NOT EXISTS (
    SELECT 1 FROM outfit_items oi JOIN items i ON i.id = oi.item_id
    WHERE oi.outfit_id = o.id AND i.archived_at IS NOT NULL
  )
  AND NOT EXISTS (
    SELECT 1 FROM unnest(sqlc.arg(terms)::text[]) AS q(term)
    WHERE strpos(s.haystack, q.term) = 0
      AND NOT (char_length(q.term) >= 4 AND word_similarity(q.term, s.haystack) >= 0.45)
  )
ORDER BY word_similarity(array_to_string(sqlc.arg(terms)::text[], ' '), lower(o.name)) DESC, o.created_at DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: SetOutfitItems :one
WITH target AS (
    UPDATE outfits SET updated_at = now()
    WHERE id = sqlc.arg(outfit_id)::uuid AND NOT is_draft
    RETURNING id
), removed AS (
    DELETE FROM outfit_items oi
    USING target
    WHERE oi.outfit_id = target.id AND NOT (oi.item_id = ANY(sqlc.arg(item_ids)::uuid[]))
), added AS (
    INSERT INTO outfit_items (outfit_id, item_id, position)
    SELECT target.id, t.item_id, (t.ord - 1)::int
    FROM target, unnest(sqlc.arg(item_ids)::uuid[]) WITH ORDINALITY AS t(item_id, ord)
    ON CONFLICT (outfit_id, item_id) DO UPDATE SET position = EXCLUDED.position
)
SELECT id FROM target;
