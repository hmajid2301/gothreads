-- name: ListCollections :many
SELECT sqlc.embed(c),
    (SELECT count(*) FROM collection_items ci JOIN items i ON i.id = ci.item_id
     WHERE ci.collection_id = c.id AND i.archived_at IS NULL AND NOT i.is_draft)::int AS active_count,
    ARRAY(
        SELECT i.image_url FROM collection_items ci JOIN items i ON i.id = ci.item_id
        WHERE ci.collection_id = c.id AND i.archived_at IS NULL AND NOT i.is_draft AND COALESCE(i.image_url, '') <> ''
        ORDER BY array_position(ARRAY['Tops','Bottoms','Dresses','Shoes','Outerwear','Accessories']::text[],
            CASE WHEN i.category = 'Outerwear' AND i.outerwear_type = 'Suit' THEN 'Bottoms' ELSE i.category END) NULLS LAST,
            i.created_at DESC, i.id
        LIMIT 4
    )::text[] AS covers
FROM collections c
WHERE (sqlc.narg(season)::text IS NULL OR c.season = sqlc.narg(season)::text)
ORDER BY c.created_at DESC, c.id;

-- name: ListCollectionPreviewItems :many
SELECT ci.collection_id, i.id, i.name, i.category, i.image_url, i.color, i.color_swatch, i.outerwear_type, i.wear_count, i.created_at
FROM collection_items ci
JOIN items i ON i.id = ci.item_id
WHERE ci.collection_id = ANY(@collection_ids::uuid[]) AND i.archived_at IS NULL AND NOT i.is_draft
ORDER BY ci.collection_id, i.wear_count DESC, i.created_at DESC, i.id;

-- name: GetCollection :one
SELECT * FROM collections WHERE id = @id;

-- name: CreateCollection :one
INSERT INTO collections (user_id, name, description, season, target_count)
VALUES (@user_id, @name, @description, sqlc.narg(season), sqlc.narg(target_count))
RETURNING *;

-- name: UpdateCollection :one
UPDATE collections SET
    name = @name,
    description = @description,
    season = sqlc.narg(season),
    target_count = sqlc.narg(target_count),
    updated_at = now()
WHERE id = @id
RETURNING *;

-- name: DeleteCollection :execrows
DELETE FROM collections WHERE id = @id;

-- name: ListCollectionItemIDs :many
SELECT item_id FROM collection_items WHERE collection_id = @collection_id ORDER BY added_at, item_id;

-- name: AddCollectionItems :execrows
INSERT INTO collection_items (collection_id, item_id, user_id)
SELECT c.id, i.id, c.user_id
FROM collections c
JOIN items i ON i.id = ANY(@item_ids::uuid[])
WHERE c.id = @collection_id
ON CONFLICT DO NOTHING;

-- name: RemoveCollectionItem :execrows
DELETE FROM collection_items WHERE collection_id = @collection_id AND item_id = @item_id;

-- name: ListCollectionsForItem :many
SELECT sqlc.embed(c),
    EXISTS (SELECT 1 FROM collection_items ci WHERE ci.collection_id = c.id AND ci.item_id = @item_id)::boolean AS is_member
FROM collections c
ORDER BY lower(c.name), c.id;
