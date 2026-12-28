package visual

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
)

var ErrCoverNotStored = errors.New("cover is not a stored image")

type Items interface {
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
	ListItems(ctx context.Context) ([]service.Item, error)
}

type Dismissals interface {
	DismissDuplicate(ctx context.Context, in DismissInput) error
	ListDismissedWith(ctx context.Context, itemID uuid.UUID) ([]uuid.UUID, error)
}

type DismissInput struct {
	ItemID      uuid.UUID
	OtherItemID uuid.UUID
}

type Photos interface {
	GetImage(ctx context.Context, key string) ([]byte, string, error)
}

type Service struct {
	logger   *slog.Logger
	embedder ai.Embedder
	store    Store
	items    Items
	photos   Photos
	rembg    service.BgRemover
	enqueuer service.ItemEmbedEnqueuer
	dismiss  Dismissals
	key      ModelKey
}

type NewServiceInput struct {
	Logger    *slog.Logger
	Embedder  ai.Embedder
	Store     Store
	Items     Items
	Photos    Photos
	BgRemover service.BgRemover
	// Enqueuer, when set, queues a missing query embedding ahead of the backfill.
	Enqueuer   service.ItemEmbedEnqueuer
	Dismissals Dismissals
	Key        ModelKey
}

func NewService(in NewServiceInput) *Service {
	return &Service{
		logger: in.Logger, embedder: in.Embedder, store: in.Store, items: in.Items,
		photos: in.Photos, rembg: in.BgRemover, enqueuer: in.Enqueuer, dismiss: in.Dismissals, key: in.Key,
	}
}

type DuplicateState struct {
	Pending bool
	Hits    []Hit
}

func (s *Service) EmbedItem(ctx context.Context, itemID uuid.UUID) error {
	item, err := s.items.GetItem(ctx, itemID)
	if errors.Is(err, service.ErrItemNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to load item to embed: %w", err)
	}
	if item.ImageURL == "" {
		return nil
	}
	if current, err := s.currentEmbedding(ctx, item); err != nil || current != nil {
		return err
	}
	key, ok := strings.CutPrefix(item.ImageURL, "/images/")
	if !ok || key == "" {
		return fmt.Errorf("failed to read cover for item %s: %w", item.ID, ErrCoverNotStored)
	}
	data, _, err := s.photos.GetImage(ctx, imageprocessing.ThumbnailKey(key, imageprocessing.ThumbnailWidth))
	if err != nil {
		if data, _, err = s.photos.GetImage(ctx, key); err != nil {
			return fmt.Errorf("failed to read cover for item %s: %w", item.ID, err)
		}
	}
	vec, err := s.embedder.EmbedImage(ctx, data)
	if err != nil {
		return err
	}
	return s.store.UpsertItemEmbedding(ctx, Embedding{ItemID: item.ID, Model: s.key.Model, Dims: s.key.Dims, ImageKey: item.ImageURL, Vector: vec})
}

func (s *Service) Similar(ctx context.Context, itemID uuid.UUID) ([]Hit, error) {
	item, vec, err := s.queryItem(ctx, itemID)
	if err != nil || vec == nil {
		return nil, err
	}
	ranked, err := s.rankPool(ctx, vec, item, nil)
	if err != nil {
		return nil, err
	}
	return similarHits(ranked, item.Category), nil
}

func (s *Service) Duplicates(ctx context.Context, itemID uuid.UUID) (DuplicateState, error) {
	item, vec, err := s.queryItem(ctx, itemID)
	if err != nil {
		return DuplicateState{}, err
	}
	if vec == nil {
		return DuplicateState{Pending: true}, nil
	}
	dismissed, err := s.dismissedWith(ctx, item.ID)
	if err != nil {
		return DuplicateState{}, err
	}
	ranked, err := s.rankPool(ctx, vec, item, dismissed)
	if err != nil {
		return DuplicateState{}, err
	}
	hits := duplicateHits(ranked, item.Category)
	for _, hit := range hits {
		s.logger.InfoContext(ctx, "visual duplicate candidate",
			slog.String("item_id", item.ID.String()), slog.String("match_id", hit.Item.ID.String()),
			slog.Float64("cosine", float64(hit.Score)), slog.String("category", item.Category))
	}
	return DuplicateState{Hits: hits}, nil
}

type SearchTextInput struct {
	Query   string
	Exclude map[uuid.UUID]bool
}

func (s *Service) SearchText(ctx context.Context, in SearchTextInput) ([]Hit, error) {
	vec, err := s.embedder.EmbedText(ctx, in.Query)
	if err != nil {
		return nil, err
	}
	ranked, err := s.rankPool(ctx, vec, service.Item{}, in.Exclude)
	if err != nil {
		return nil, err
	}
	return textHits(ranked, in.Exclude), nil
}

func (s *Service) SearchPhoto(ctx context.Context, image []byte) ([]HitGroup, error) {
	if s.rembg != nil {
		if clean, err := s.rembg.RemoveBackground(ctx, image); err == nil {
			image = clean
		} else {
			s.logger.WarnContext(ctx, "failed to remove background for photo search; embedding the original", slog.Any("error", err))
		}
	}
	vec, err := s.embedder.EmbedImage(ctx, image)
	if err != nil {
		return nil, err
	}
	ranked, err := s.rankPool(ctx, vec, service.Item{}, nil)
	if err != nil {
		return nil, err
	}
	return photoGroups(ranked), nil
}

func (s *Service) SimilarToProduct(ctx context.Context, in service.SimilarToProductInput) ([]uuid.UUID, error) {
	vec, err := s.embedder.EmbedImage(ctx, in.Image)
	if err != nil {
		return nil, err
	}
	ranked, err := s.rankPool(ctx, vec, service.Item{}, nil)
	if err != nil {
		return nil, err
	}
	return productHits(ranked, in.Category), nil
}

func (s *Service) StylePrefilter(ctx context.Context, base service.Item, candidates []service.Item) []service.Item {
	vectors, err := s.store.ListCurrentItemEmbeddings(ctx, s.key)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to load embeddings for style matches", slog.Any("error", err))
		return candidates
	}
	return prefilter(base, candidates, vectors)
}

func (s *Service) Progress(ctx context.Context) (indexed, total int, err error) {
	p, err := s.store.CountProgress(ctx, s.key)
	if err != nil {
		return 0, 0, err
	}
	return p.Indexed, p.Total, nil
}

func (s *Service) queryItem(ctx context.Context, itemID uuid.UUID) (service.Item, []float32, error) {
	item, err := s.items.GetItem(ctx, itemID)
	if err != nil {
		return service.Item{}, nil, err
	}
	current, err := s.currentEmbedding(ctx, item)
	if err != nil {
		return item, nil, err
	}
	if current == nil {
		s.requestEmbedding(ctx, item)
		return item, nil, nil
	}
	return item, current.Vector, nil
}

func (s *Service) requestEmbedding(ctx context.Context, item service.Item) {
	if s.enqueuer == nil || item.ImageURL == "" {
		return
	}
	if err := s.enqueuer.EnqueueItemEmbed(ctx, service.EnqueueItemEmbedInput{UserID: item.UserID, ItemID: item.ID}); err != nil {
		s.logger.WarnContext(ctx, "failed to request item embedding", slog.String("item_id", item.ID.String()), slog.Any("error", err))
	}
}

func (s *Service) currentEmbedding(ctx context.Context, item service.Item) (*Embedding, error) {
	e, err := s.store.GetItemEmbedding(ctx, item.ID)
	if errors.Is(err, service.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !e.Current(item.ImageURL, s.key) {
		return nil, nil
	}
	return &e, nil
}

func (s *Service) DismissDuplicate(ctx context.Context, in DismissInput) error {
	if in.ItemID == in.OtherItemID {
		return service.ErrInvalidItem
	}
	for _, id := range []uuid.UUID{in.ItemID, in.OtherItemID} {
		if _, err := s.items.GetItem(ctx, id); err != nil {
			return fmt.Errorf("failed to load item to dismiss: %w", err)
		}
	}
	if s.dismiss == nil {
		return nil
	}
	if err := s.dismiss.DismissDuplicate(ctx, in); err != nil {
		return fmt.Errorf("failed to dismiss duplicate: %w", err)
	}
	return nil
}

func (s *Service) dismissedWith(ctx context.Context, itemID uuid.UUID) (map[uuid.UUID]bool, error) {
	if s.dismiss == nil {
		return nil, nil
	}
	ids, err := s.dismiss.ListDismissedWith(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list dismissed look-alikes: %w", err)
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (s *Service) rankPool(ctx context.Context, vec []float32, query service.Item, skip map[uuid.UUID]bool) ([]Hit, error) {
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load visual search pool: %w", err)
	}
	vectors, err := s.store.ListCurrentItemEmbeddings(ctx, s.key)
	if err != nil {
		return nil, err
	}
	return collapseCopies(rank(vec, hitPool(items, vectors, query, skippedGroups(items, skip))), items), nil
}
