-- name: UpsertItemEmbedding :exec
INSERT INTO item_embeddings (item_id, user_id, model, dims, image_key, embedding)
SELECT i.id, i.user_id, sqlc.arg(model)::text, sqlc.arg(dims)::int, sqlc.arg(image_key)::text, sqlc.arg(embedding)::real[]
FROM items i WHERE i.id = sqlc.arg(item_id)::uuid
ON CONFLICT (item_id) DO UPDATE SET
    model = EXCLUDED.model,
    dims = EXCLUDED.dims,
    image_key = EXCLUDED.image_key,
    embedding = EXCLUDED.embedding,
    embedded_at = now();

-- name: GetItemEmbedding :one
SELECT item_id, model, dims, image_key, embedding FROM item_embeddings WHERE item_id = $1;

-- name: ListCurrentItemEmbeddings :many
SELECT e.item_id, e.embedding
FROM item_embeddings e
JOIN items i ON i.id = e.item_id AND i.image_url = e.image_key
WHERE e.model = sqlc.arg(model)::text AND e.dims = sqlc.arg(dims)::int;

-- name: CountItemEmbeddingProgress :one
SELECT
    count(*)::int AS total,
    count(e.item_id) FILTER (WHERE e.image_key = i.image_url AND e.model = sqlc.arg(model)::text AND e.dims = sqlc.arg(dims)::int)::int AS indexed
FROM items i
LEFT JOIN item_embeddings e ON e.item_id = i.id
WHERE COALESCE(i.image_url, '') <> '';

-- name: HasPendingItemEmbedJob :one
SELECT EXISTS (
    SELECT 1 FROM jobs
    WHERE kind = 'item.embed' AND resource_id = sqlc.arg(item_id)::uuid
      AND status IN ('pending', 'queued', 'processing')
)::boolean;
