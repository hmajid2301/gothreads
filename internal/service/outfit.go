package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
)

var (
	ErrOutfitNotFound = errors.New("outfit not found")
	ErrInvalidOutfit  = errors.New("invalid outfit data")
)

type OutfitStore interface {
	CreateOutfit(ctx context.Context, arg db.CreateOutfitParams) (db.Outfit, error)
	ListOutfits(ctx context.Context) ([]db.Outfit, error)
	GetOutfit(ctx context.Context, id uuid.UUID) (db.Outfit, error)
	DeleteOutfit(ctx context.Context, id uuid.UUID) error
	AddItemToOutfit(ctx context.Context, arg db.AddItemToOutfitParams) error
	GetOutfitItems(ctx context.Context, outfitID uuid.UUID) ([]db.Item, error)
}

type ItemLister interface {
	ListItems(ctx context.Context) ([]Item, error)
	ListItemsByID(ctx context.Context, itemIDs []uuid.UUID) ([]Item, error)
}

type OutfitSuggester interface {
	SuggestOutfit(ctx context.Context, occasion string, items []ai.ItemSummary) (ai.OutfitSuggestion, error)
}

type OutfitRater interface {
	RateOutfit(ctx context.Context, items []ai.ItemSummary) (ai.OutfitRating, error)
}

type OutfitService struct {
	logger     *slog.Logger
	store      OutfitStore
	itemLister ItemLister
	suggester  OutfitSuggester
	rater      OutfitRater
	jobs       OutfitJobStore
	dispatcher OutfitJobDispatcher
}

func NewOutfitService(logger *slog.Logger, store OutfitStore, itemLister ItemLister, suggester OutfitSuggester, rater OutfitRater, jobs OutfitJobStore, dispatcher OutfitJobDispatcher) *OutfitService {
	return &OutfitService{
		logger:     logger,
		store:      store,
		itemLister: itemLister,
		suggester:  suggester,
		rater:      rater,
		jobs:       jobs,
		dispatcher: dispatcher,
	}
}

type Outfit struct {
	ID          uuid.UUID
	Name        string
	Description string
	Items       []Item
	CreatedAt   time.Time
}

type CreateOutfitInput struct {
	Name        string
	Description string
	ItemIDs     []uuid.UUID
}

func (s *OutfitService) CreateOutfit(ctx context.Context, userID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	if input.Name == "" {
		return Outfit{}, ErrInvalidOutfit
	}
	if len(input.ItemIDs) == 0 {
		return Outfit{}, ErrInvalidOutfit
	}

	outfit, err := s.store.CreateOutfit(ctx, db.CreateOutfitParams{
		UserID:      userID,
		Name:        input.Name,
		Description: toPtr(input.Description),
	})
	if err != nil {
		return Outfit{}, fmt.Errorf("create outfit: %w", err)
	}

	for _, itemID := range input.ItemIDs {
		if err := s.store.AddItemToOutfit(ctx, db.AddItemToOutfitParams{
			OutfitID: outfit.ID,
			ItemID:   itemID,
		}); err != nil {
			return Outfit{}, fmt.Errorf("add item to outfit: %w", err)
		}
	}

	items, err := s.getOutfitItems(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("get outfit items: %w", err)
	}

	return toOutfit(outfit, items), nil
}

func (s *OutfitService) ListOutfits(ctx context.Context) ([]Outfit, error) {
	outfits, err := s.store.ListOutfits(ctx)
	if err != nil {
		return nil, fmt.Errorf("list outfits: %w", err)
	}

	result := make([]Outfit, len(outfits))
	for i, o := range outfits {
		items, err := s.getOutfitItems(ctx, o.ID)
		if err != nil {
			return nil, fmt.Errorf("get items for outfit %s: %w", o.ID, err)
		}
		result[i] = toOutfit(o, items)
	}

	return result, nil
}

func (s *OutfitService) GetOutfit(ctx context.Context, outfitID uuid.UUID) (Outfit, error) {
	outfit, err := s.store.GetOutfit(ctx, outfitID)
	if err != nil {
		if isNotFound(err) || isRLSViolation(err) {
			return Outfit{}, ErrOutfitNotFound
		}
		return Outfit{}, fmt.Errorf("get outfit: %w", err)
	}

	items, err := s.getOutfitItems(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("get outfit items: %w", err)
	}

	return toOutfit(outfit, items), nil
}

func (s *OutfitService) DeleteOutfit(ctx context.Context, outfitID uuid.UUID) error {
	err := s.store.DeleteOutfit(ctx, outfitID)
	if err != nil {
		if isNotFound(err) || isRLSViolation(err) {
			return ErrOutfitNotFound
		}
		return fmt.Errorf("delete outfit: %w", err)
	}
	return nil
}

func (s *OutfitService) ListItemsForBuilder(ctx context.Context) ([]Item, error) {
	items, err := s.itemLister.ListItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("list items for builder: %w", err)
	}
	return items, nil
}

func (s *OutfitService) SuggestOutfit(ctx context.Context, occasion string) (ai.OutfitSuggestion, error) {
	s.logger.DebugContext(ctx, "ai outfit suggestion started", "occasion", occasion)

	items, err := s.itemLister.ListItems(ctx)
	if err != nil {
		return ai.OutfitSuggestion{}, fmt.Errorf("list items for suggestion: %w", err)
	}

	summaries := make([]ai.ItemSummary, len(items))
	for i, item := range items {
		summaries[i] = ai.ItemSummary{
			ID:       item.ID.String(),
			Name:     item.Name,
			Category: item.Category,
			Color:    item.Color,
			ImageURL: item.ImageURL,
		}
	}

	s.logger.DebugContext(ctx, "ai generating outfit suggestion", "item_count", len(summaries), "occasion", occasion)
	result, err := s.suggester.SuggestOutfit(ctx, occasion, summaries)
	if err != nil {
		s.logger.WarnContext(ctx, "ai outfit suggestion failed", "error", err, "occasion", occasion)
		return ai.OutfitSuggestion{}, err
	}

	s.logger.DebugContext(ctx, "ai outfit suggestion complete", "suggested_items", len(result.Items))
	return result, nil
}

func (s *OutfitService) RateOutfit(ctx context.Context, itemIDs []uuid.UUID) (ai.OutfitRating, error) {
	s.logger.DebugContext(ctx, "ai outfit rating started", "item_count", len(itemIDs))

	items, err := s.itemLister.ListItemsByID(ctx, itemIDs)
	if err != nil {
		return ai.OutfitRating{}, fmt.Errorf("list items for rating: %w", err)
	}

	var summaries []ai.ItemSummary
	for _, item := range items {
		summaries = append(summaries, ai.ItemSummary{
			ID:       item.ID.String(),
			Name:     item.Name,
			Category: item.Category,
			Color:    item.Color,
		})
	}

	if len(summaries) == 0 {
		return ai.OutfitRating{}, fmt.Errorf("no items selected for rating")
	}

	s.logger.DebugContext(ctx, "ai generating outfit rating", "item_count", len(summaries))
	result, err := s.rater.RateOutfit(ctx, summaries)
	if err != nil {
		s.logger.WarnContext(ctx, "ai outfit rating failed", "error", err)
		return ai.OutfitRating{}, err
	}

	s.logger.DebugContext(ctx, "ai outfit rating complete", "score", result.Score)
	return result, nil
}

func (s *OutfitService) getOutfitItems(ctx context.Context, outfitID uuid.UUID) ([]Item, error) {
	items, err := s.store.GetOutfitItems(ctx, outfitID)
	if err != nil {
		return nil, err
	}

	return toItems(items), nil
}

func toItems(items []db.Item) []Item {
	out := make([]Item, len(items))
	for i, item := range items {
		out[i] = toItem(item)
	}
	return out
}

func toOutfit(o db.Outfit, items []Item) Outfit {
	return Outfit{
		ID:          o.ID,
		Name:        o.Name,
		Description: ptrToString(o.Description),
		Items:       items,
		CreatedAt:   timeFromTimestamptz(o.CreatedAt),
	}
}
