package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service/visual"
	"gothreads/internal/store/db"
)

type EmbeddingStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewEmbeddingStore(pool *pgxpool.Pool) *EmbeddingStore {
	return &EmbeddingStore{pool: pool, queries: db.New(pool)}
}

func (s *EmbeddingStore) GetItemEmbedding(ctx context.Context, itemID uuid.UUID) (visual.Embedding, error) {
	row, err := s.queries.GetItemEmbedding(ctx, itemID)
	if err != nil {
		return visual.Embedding{}, fmt.Errorf("failed to get item embedding: %w", mapNotFound(err))
	}
	return visual.Embedding{ItemID: row.ItemID, Model: row.Model, Dims: int(row.Dims), ImageKey: row.ImageKey, Vector: row.Embedding}, nil
}

func (s *EmbeddingStore) ListCurrentItemEmbeddings(ctx context.Context, key visual.ModelKey) (map[uuid.UUID][]float32, error) {
	rows, err := s.queries.ListCurrentItemEmbeddings(ctx, db.ListCurrentItemEmbeddingsParams{Model: key.Model, Dims: int32(key.Dims)}) //nolint:gosec // dims is a small config value
	if err != nil {
		return nil, fmt.Errorf("failed to list item embeddings: %w", err)
	}
	out := make(map[uuid.UUID][]float32, len(rows))
	for _, row := range rows {
		out[row.ItemID] = row.Embedding
	}
	return out, nil
}

func (s *EmbeddingStore) UpsertItemEmbedding(ctx context.Context, e visual.Embedding) error {
	if err := s.queries.UpsertItemEmbedding(ctx, db.UpsertItemEmbeddingParams{
		ItemID: e.ItemID, Model: e.Model, Dims: int32(e.Dims), ImageKey: e.ImageKey, Embedding: e.Vector, //nolint:gosec // dims is a small config value
	}); err != nil {
		return fmt.Errorf("failed to upsert item embedding: %w", err)
	}
	return nil
}

func (s *EmbeddingStore) CountProgress(ctx context.Context, key visual.ModelKey) (visual.Progress, error) {
	row, err := s.queries.CountItemEmbeddingProgress(ctx, db.CountItemEmbeddingProgressParams{Model: key.Model, Dims: int32(key.Dims)}) //nolint:gosec // dims is a small config value
	if err != nil {
		return visual.Progress{}, fmt.Errorf("failed to count item embeddings: %w", err)
	}
	return visual.Progress{Indexed: int(row.Indexed), Total: int(row.Total)}, nil
}

func (s *EmbeddingStore) HasPendingItemEmbedJob(ctx context.Context, itemID uuid.UUID) (bool, error) {
	pending, err := s.queries.HasPendingItemEmbedJob(ctx, itemID)
	if err != nil {
		return false, fmt.Errorf("failed to check pending embed job: %w", err)
	}
	return pending, nil
}

func (s *EmbeddingStore) ListItemsNeedingEmbedding(ctx context.Context, in visual.ListNeedingEmbeddingInput) ([]visual.SweepCandidate, error) {
	rows, err := s.pool.Query(ctx, `SELECT item_id, user_id FROM public.list_items_needing_embedding($1, $2, $3)`, in.Key.Model, in.Key.Dims, in.Limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query items needing embedding: %w", err)
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[visual.SweepCandidate])
	if err != nil {
		return nil, fmt.Errorf("failed to read items needing embedding: %w", err)
	}
	return candidates, nil
}

func (s *EmbeddingStore) DeleteOrphanItemEmbeddings(ctx context.Context) (int64, error) {
	var n int64
	if err := s.pool.QueryRow(ctx, `SELECT public.delete_orphan_item_embeddings()`).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to delete orphan item embeddings: %w", err)
	}
	return n, nil
}

func (s *EmbeddingStore) PruneItemEmbedJobs(ctx context.Context) (int64, error) {
	var n int64
	if err := s.pool.QueryRow(ctx, `SELECT public.prune_item_embed_jobs()`).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to prune item embed jobs: %w", err)
	}
	return n, nil
}
