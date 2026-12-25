package visual

import (
	"context"

	"github.com/gofrs/uuid/v5"
)

type ModelKey struct {
	Model string
	Dims  int
}

type Embedding struct {
	ItemID   uuid.UUID
	Model    string
	Dims     int
	ImageKey string
	Vector   []float32
}

func (e Embedding) Current(imageURL string, key ModelKey) bool {
	return imageURL != "" && e.ImageKey == imageURL && e.Model == key.Model && e.Dims == key.Dims && len(e.Vector) == key.Dims
}

type Progress struct {
	Indexed int
	Total   int
}

type Store interface {
	GetItemEmbedding(ctx context.Context, itemID uuid.UUID) (Embedding, error)
	ListCurrentItemEmbeddings(ctx context.Context, key ModelKey) (map[uuid.UUID][]float32, error)
	UpsertItemEmbedding(ctx context.Context, e Embedding) error
	CountProgress(ctx context.Context, key ModelKey) (Progress, error)
}

type SweepCandidate struct {
	ItemID uuid.UUID
	UserID uuid.UUID
}

type ListNeedingEmbeddingInput struct {
	Key   ModelKey
	Limit int
}

type SweepStore interface {
	ListItemsNeedingEmbedding(ctx context.Context, in ListNeedingEmbeddingInput) ([]SweepCandidate, error)
	DeleteOrphanItemEmbeddings(ctx context.Context) (int64, error)
	PruneItemEmbedJobs(ctx context.Context) (int64, error)
}
