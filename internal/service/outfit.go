package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

var (
	ErrOutfitNotFound = errors.New("outfit not found")
	ErrInvalidOutfit  = errors.New("invalid outfit data")
)

// Occasions are the outfit occasions, shared by the builder's AI suggestion
// and saved outfits' primary occasion.
var Occasions = []string{"Casual", "Business Casual", "Date Night", "Formal", "Athletic", "Weekend", "Travel"}

type CreateOutfitParams struct {
	UserID      uuid.UUID
	Name        string
	Description string
	// Occasion is empty when the outfit has none.
	Occasion string
}

type UpdateOutfitParams struct {
	ID          uuid.UUID
	Name        string
	Description string
	Occasion    string
	ItemIDs     []uuid.UUID
}

type AddItemToOutfitParams struct {
	OutfitID uuid.UUID
	ItemID   uuid.UUID
}

type OutfitStore interface {
	CreateOutfit(ctx context.Context, params CreateOutfitParams) (Outfit, error)
	// ListOutfits lists outfits with the occasion, or all of them when it is empty.
	ListOutfits(ctx context.Context, occasion string) ([]Outfit, error)
	GetOutfit(ctx context.Context, id uuid.UUID) (Outfit, error)
	DeleteOutfit(ctx context.Context, id uuid.UUID) error
	UpdateOutfit(ctx context.Context, params UpdateOutfitParams) (Outfit, error)
	AddItemToOutfit(ctx context.Context, params AddItemToOutfitParams) error
	GetOutfitItems(ctx context.Context, outfitID uuid.UUID) ([]Item, error)
}

type ItemLister interface {
	ListItems(ctx context.Context) ([]Item, error)
	ListItemsByID(ctx context.Context, itemIDs []uuid.UUID) ([]Item, error)
}

type OutfitSuggester interface {
	SuggestOutfit(ctx context.Context, input ai.SuggestOutfitInput) (ai.OutfitSuggestion, error)
}

// TodayWeather reports the weather at the current user's saved location.
type TodayWeather interface {
	Today(ctx context.Context) (WeatherReport, error)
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
	weather    TodayWeather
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

// WithWeather makes AI suggestions consider today's weather at the user's
// saved location.
func (s *OutfitService) WithWeather(weather TodayWeather) *OutfitService {
	s.weather = weather
	return s
}

type Outfit struct {
	ID          uuid.UUID
	Name        string
	Description string
	Occasion    string
	Items       []Item
	CreatedAt   time.Time
}

type CreateOutfitInput struct {
	Name        string
	Description string
	Occasion    string
	ItemIDs     []uuid.UUID
}

func (s *OutfitService) CreateOutfit(ctx context.Context, userID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	if input.Name == "" {
		return Outfit{}, ErrInvalidOutfit
	}
	if len(input.ItemIDs) == 0 {
		return Outfit{}, ErrInvalidOutfit
	}

	outfit, err := s.store.CreateOutfit(ctx, CreateOutfitParams{
		UserID:      userID,
		Name:        input.Name,
		Description: input.Description,
		Occasion:    input.Occasion,
	})
	if err != nil {
		return Outfit{}, fmt.Errorf("create outfit: %w", err)
	}

	for _, itemID := range input.ItemIDs {
		if err := s.store.AddItemToOutfit(ctx, AddItemToOutfitParams{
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
	outfit.Items = items

	return outfit, nil
}

// UpdateOutfit replaces an outfit's name, description, occasion and items. Calendar days
// keep pointing at the outfit and wear history is untouched.
func (s *OutfitService) UpdateOutfit(ctx context.Context, outfitID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	if input.Name == "" || len(input.ItemIDs) == 0 {
		return Outfit{}, ErrInvalidOutfit
	}

	outfit, err := s.store.UpdateOutfit(ctx, UpdateOutfitParams{
		ID:          outfitID,
		Name:        input.Name,
		Description: input.Description,
		Occasion:    input.Occasion,
		ItemIDs:     input.ItemIDs,
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Outfit{}, ErrOutfitNotFound
		}
		return Outfit{}, fmt.Errorf("failed to update outfit: %w", err)
	}

	items, err := s.getOutfitItems(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to get outfit items: %w", err)
	}
	outfit.Items = items

	return outfit, nil
}

func (s *OutfitService) ListOutfits(ctx context.Context) ([]Outfit, error) {
	return s.ListOutfitsByOccasion(ctx, "")
}

// ListOutfitsByOccasion lists outfits with the occasion, or all of them when it is empty.
func (s *OutfitService) ListOutfitsByOccasion(ctx context.Context, occasion string) ([]Outfit, error) {
	outfits, err := s.store.ListOutfits(ctx, occasion)
	if err != nil {
		return nil, fmt.Errorf("list outfits: %w", err)
	}

	result := make([]Outfit, len(outfits))
	for i, o := range outfits {
		items, err := s.getOutfitItems(ctx, o.ID)
		if err != nil {
			return nil, fmt.Errorf("get items for outfit %s: %w", o.ID, err)
		}
		o.Items = items
		result[i] = o
	}

	return result, nil
}

func (s *OutfitService) GetOutfit(ctx context.Context, outfitID uuid.UUID) (Outfit, error) {
	outfit, err := s.store.GetOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Outfit{}, ErrOutfitNotFound
		}
		return Outfit{}, fmt.Errorf("get outfit: %w", err)
	}

	items, err := s.getOutfitItems(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("get outfit items: %w", err)
	}
	outfit.Items = items

	return outfit, nil
}

func (s *OutfitService) DeleteOutfit(ctx context.Context, outfitID uuid.UUID) error {
	err := s.store.DeleteOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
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

	weather := s.weatherSummary(ctx)
	s.logger.DebugContext(ctx, "ai generating outfit suggestion", "item_count", len(summaries), "occasion", occasion, "weather", weather)
	result, err := s.suggester.SuggestOutfit(ctx, ai.SuggestOutfitInput{Occasion: occasion, Items: summaries, Weather: weather})
	if err != nil {
		s.logger.WarnContext(ctx, "ai outfit suggestion failed", "error", err, "occasion", occasion)
		return ai.OutfitSuggestion{}, err
	}

	s.logger.DebugContext(ctx, "ai outfit suggestion complete", "suggested_items", len(result.Items))
	return result, nil
}

// weatherSummary describes today's weather for the AI prompt, or "" when there
// is no location or no forecast. It never fails the suggestion.
func (s *OutfitService) weatherSummary(ctx context.Context) string {
	if s.weather == nil {
		return ""
	}
	report, err := s.weather.Today(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "weather for outfit suggestion unavailable", slog.Any("error", err))
		return ""
	}
	if report.Location == nil || report.Weather == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", report.Location.Name, report.Weather.Summary())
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
	return s.store.GetOutfitItems(ctx, outfitID)
}
