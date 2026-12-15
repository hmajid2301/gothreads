package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
)

var (
	ErrOutfitNotFound = errors.New("outfit not found")
	ErrInvalidOutfit  = errors.New("invalid outfit data")
	ErrNoItemsSelected = errors.New("no items selected")
	ErrOutfitNotDraft  = errors.New("outfit is not a draft")
)

const nameOutfitTimeout = 10 * time.Second

var NameCategoryOrder = []string{"Outerwear", "Tops", "Dresses", "Bottoms", "Shoes", "Accessories"}

func FlatLayLayer(item Item) int {
	switch {
	case item.Category == "Accessories" && item.AccessoryType == "Hat":
		return 0
	case item.Category == "Outerwear":
		return 1
	case item.Category == "Dresses" || item.Category == "Tops":
		return 2
	case item.Category == "Bottoms":
		return 3
	case item.Category == "Accessories" && item.AccessoryType == "Socks":
		return 4
	case item.Category == "Shoes":
		return 5
	default:
		return 6
	}
}

type CreateOutfitParams struct {
	UserID      uuid.UUID
	Name        string
	Description string
	Tags        []string
	Seasons     []string
	IsDraft     bool
}

type UpdateOutfitParams struct {
	ID          uuid.UUID
	Name        string
	Description string
	Tags        []string
	Seasons     []string
	ItemIDs     []uuid.UUID
	Positions   []int32
	OnlyDraft   bool
	Publish     bool
}

// OutfitFilter narrows the outfit list; every set field must match.
type OutfitFilter struct {
	Tag       string
	Favourite bool
	Season    string
}

func (f OutfitFilter) Active() bool {
	return f.Tag != "" || f.Favourite || f.Season != ""
}

type AddItemToOutfitParams struct {
	OutfitID uuid.UUID
	ItemID   uuid.UUID
	Position int32
}

type OutfitStore interface {
	CreateOutfit(ctx context.Context, params CreateOutfitParams) (Outfit, error)
	ListOutfits(ctx context.Context, filter OutfitFilter) ([]Outfit, error)
	SetOutfitFavourite(ctx context.Context, outfitID uuid.UUID, favourite bool) (Outfit, error)
	ListTagCounts(ctx context.Context) ([]TagCount, error)
	GetOutfit(ctx context.Context, id uuid.UUID) (Outfit, error)
	DeleteOutfit(ctx context.Context, id uuid.UUID) error
	ListDraftOutfits(ctx context.Context, limit int32) ([]Outfit, error)
	DeleteOutfitDraft(ctx context.Context, id uuid.UUID) error
	UpdateOutfit(ctx context.Context, params UpdateOutfitParams) (Outfit, error)
	AddItemToOutfit(ctx context.Context, params AddItemToOutfitParams) error
	GetOutfitItems(ctx context.Context, outfitID uuid.UUID) ([]Item, error)
	GetOutfitWearStats(ctx context.Context, outfitID uuid.UUID) (int, time.Time, error)
	CreateOutfitPhoto(ctx context.Context, params CreateOutfitPhotoParams) (OutfitPhoto, error)
	ListOutfitPhotos(ctx context.Context, outfitID uuid.UUID) ([]OutfitPhoto, error)
	DeleteOutfitPhoto(ctx context.Context, outfitID, photoID uuid.UUID) (string, error)
	GetOutfitCover(ctx context.Context, outfitID uuid.UUID) (string, error)
}

type ItemLister interface {
	ListItems(ctx context.Context) ([]Item, error)
	ListItemsByID(ctx context.Context, itemIDs []uuid.UUID) ([]Item, error)
}

type OutfitSuggester interface {
	SuggestOutfit(ctx context.Context, input ai.SuggestOutfitInput) (ai.OutfitSuggestion, error)
}

type TodayWeather interface {
	Today(ctx context.Context) (WeatherReport, error)
}

type OutfitNamer interface {
	NameOutfit(ctx context.Context, items []ai.ItemSummary) (ai.OutfitName, error)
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
	photos     ImageStorage
	namer      OutfitNamer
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

func (s *OutfitService) WithWeather(weather TodayWeather) *OutfitService {
	s.weather = weather
	return s
}

func (s *OutfitService) WithPhotoStorage(photos ImageStorage) *OutfitService {
	s.photos = photos
	return s
}

type Outfit struct {
	ID          uuid.UUID
	Name        string
	Description string
	Tags        []string
	Favourite   bool
	IsDraft     bool
	Seasons     []string
	Cover       string
	Items       []Item
	Photos      []OutfitPhoto
	CreatedAt   time.Time
	WornCount   int
	LastWorn    time.Time
}

type OutfitPhoto struct {
	ID        uuid.UUID
	ImageURL  string
	CreatedAt time.Time
}

type CreateOutfitPhotoParams struct {
	OutfitID uuid.UUID
	ImageURL string
}

type CreateOutfitInput struct {
	Name        string
	Description string
	Tags        []string
	Seasons     []string
	ItemIDs     []uuid.UUID
}

type TagCount struct {
	Tag string
	N   int
}

func (s *OutfitService) CreateOutfit(ctx context.Context, userID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	input, err := s.withDefaultName(ctx, input)
	if err != nil {
		return Outfit{}, err
	}

	outfit, err := s.store.CreateOutfit(ctx, CreateOutfitParams{
		UserID:      userID,
		Name:        input.Name,
		Description: input.Description,
		Tags:        input.Tags,
		Seasons:     input.Seasons,
	})
	if err != nil {
		return Outfit{}, fmt.Errorf("create outfit: %w", err)
	}

	for i, itemID := range input.ItemIDs {
		if err := s.store.AddItemToOutfit(ctx, AddItemToOutfitParams{
			OutfitID: outfit.ID,
			ItemID:   itemID,
			Position: int32(i),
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

func (s *OutfitService) UpdateOutfit(ctx context.Context, outfitID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	input, err := s.withDefaultName(ctx, input)
	if err != nil {
		return Outfit{}, err
	}
	return s.updateOutfit(ctx, updateOutfitInput{ID: outfitID, Input: input})
}

func (s *OutfitService) CreateDraft(ctx context.Context, userID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	input, err := normalizeDraft(input)
	if err != nil {
		return Outfit{}, err
	}

	outfit, err := s.store.CreateOutfit(ctx, CreateOutfitParams{
		UserID:      userID,
		Name:        input.Name,
		Description: input.Description,
		Tags:        input.Tags,
		Seasons:     input.Seasons,
		IsDraft:     true,
	})
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to create outfit draft: %w", err)
	}

	for i, itemID := range input.ItemIDs {
		if err := s.store.AddItemToOutfit(ctx, AddItemToOutfitParams{OutfitID: outfit.ID, ItemID: itemID, Position: int32(i)}); err != nil {
			return Outfit{}, fmt.Errorf("failed to add item to outfit draft: %w", err)
		}
	}
	outfit.Items, err = s.getOutfitItems(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to get outfit draft items: %w", err)
	}
	return outfit, nil
}

func (s *OutfitService) SaveDraft(ctx context.Context, outfitID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	if err := s.requireDraft(ctx, outfitID); err != nil {
		return Outfit{}, err
	}
	input, err := normalizeDraft(input)
	if err != nil {
		return Outfit{}, err
	}
	return s.updateOutfit(ctx, updateOutfitInput{ID: outfitID, Input: input, OnlyDraft: true})
}

func (s *OutfitService) PublishDraft(ctx context.Context, outfitID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	if err := s.requireDraft(ctx, outfitID); err != nil {
		return Outfit{}, err
	}
	input, err := s.withDefaultName(ctx, input)
	if err != nil {
		return Outfit{}, err
	}
	return s.updateOutfit(ctx, updateOutfitInput{ID: outfitID, Input: input, OnlyDraft: true, Publish: true})
}

func (s *OutfitService) DeleteDraft(ctx context.Context, outfitID uuid.UUID) error {
	if err := s.store.DeleteOutfitDraft(ctx, outfitID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrOutfitNotFound
		}
		return fmt.Errorf("failed to delete outfit draft: %w", err)
	}
	return nil
}

func (s *OutfitService) ListDraftOutfits(ctx context.Context, limit int32) ([]Outfit, error) {
	outfits, err := s.store.ListDraftOutfits(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list draft outfits: %w", err)
	}
	for i := range outfits {
		outfits[i].Items, err = s.getOutfitItems(ctx, outfits[i].ID)
		if err != nil {
			return nil, fmt.Errorf("failed to get items for draft %s: %w", outfits[i].ID, err)
		}
	}
	return outfits, nil
}

func (s *OutfitService) requireDraft(ctx context.Context, outfitID uuid.UUID) error {
	outfit, err := s.store.GetOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrOutfitNotFound
		}
		return fmt.Errorf("failed to get outfit: %w", err)
	}
	if !outfit.IsDraft {
		return ErrOutfitNotDraft
	}
	return nil
}

func normalizeDraft(input CreateOutfitInput) (CreateOutfitInput, error) {
	tags, err := NormalizeTags(input.Tags)
	if err != nil {
		return input, err
	}
	input.Tags = tags
	input.Name = strings.TrimSpace(input.Name)
	return input, nil
}

type updateOutfitInput struct {
	ID        uuid.UUID
	Input     CreateOutfitInput
	OnlyDraft bool
	Publish   bool
}

func (s *OutfitService) updateOutfit(ctx context.Context, in updateOutfitInput) (Outfit, error) {
	input := in.Input
	positions := make([]int32, len(input.ItemIDs))
	for i := range input.ItemIDs {
		positions[i] = int32(i)
	}

	outfit, err := s.store.UpdateOutfit(ctx, UpdateOutfitParams{
		ID:          in.ID,
		Name:        input.Name,
		Description: input.Description,
		Tags:        input.Tags,
		Seasons:     input.Seasons,
		ItemIDs:     input.ItemIDs,
		Positions:   positions,
		OnlyDraft:   in.OnlyDraft,
		Publish:     in.Publish,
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
	return s.FilterOutfits(ctx, OutfitFilter{})
}

func (s *OutfitService) ListTagCounts(ctx context.Context) ([]TagCount, error) {
	counts, err := s.store.ListTagCounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list tag counts: %w", err)
	}
	return counts, nil
}

func (s *OutfitService) FilterOutfits(ctx context.Context, filter OutfitFilter) ([]Outfit, error) {
	outfits, err := s.store.ListOutfits(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list outfits: %w", err)
	}

	result := make([]Outfit, len(outfits))
	for i, o := range outfits {
		items, err := s.getOutfitItems(ctx, o.ID)
		if err != nil {
			return nil, fmt.Errorf("get items for outfit %s: %w", o.ID, err)
		}
		cover, err := s.store.GetOutfitCover(ctx, o.ID)
		if err != nil {
			return nil, fmt.Errorf("get cover for outfit %s: %w", o.ID, err)
		}
		o.Items = items
		o.Cover = cover
		result[i] = o
	}

	return result, nil
}

func (s *OutfitService) SetFavourite(ctx context.Context, outfitID uuid.UUID, favourite bool) (Outfit, error) {
	outfit, err := s.store.SetOutfitFavourite(ctx, outfitID, favourite)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Outfit{}, ErrOutfitNotFound
		}
		return Outfit{}, fmt.Errorf("failed to set outfit favourite: %w", err)
	}
	return outfit, nil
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
	cover, err := s.store.GetOutfitCover(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("get outfit cover: %w", err)
	}
	photos, err := s.store.ListOutfitPhotos(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("get outfit photos: %w", err)
	}
	outfit.WornCount, outfit.LastWorn, err = s.store.GetOutfitWearStats(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to get outfit wear stats: %w", err)
	}
	outfit.Items = items
	outfit.Cover = cover
	outfit.Photos = photos

	return outfit, nil
}

func (s *OutfitService) CreateOutfitPhoto(ctx context.Context, userID, outfitID uuid.UUID, imageData []byte) (OutfitPhoto, error) {
	if s.photos == nil {
		return OutfitPhoto{}, errors.New("photo storage unavailable")
	}

	processed, err := imageprocessing.ProcessImage(imageData)
	if err != nil {
		return OutfitPhoto{}, fmt.Errorf("failed to process outfit photo: %w", err)
	}

	media := imageprocessing.DetectMedia(processed)
	key := fmt.Sprintf("outfit-photos/%s/%s%s", outfitID.String(), uuid.Must(uuid.NewV7()).String(), media.Extension)
	if err := s.photos.UploadImage(ctx, userID, processed, key, media.ContentType); err != nil {
		return OutfitPhoto{}, fmt.Errorf("failed to upload outfit photo: %w", err)
	}

	photo, err := s.store.CreateOutfitPhoto(ctx, CreateOutfitPhotoParams{OutfitID: outfitID, ImageURL: imageProxyURL(key)})
	if err != nil {
		_ = s.photos.DeleteImage(ctx, key)
		return OutfitPhoto{}, fmt.Errorf("failed to save outfit photo: %w", err)
	}

	return photo, nil
}

func (s *OutfitService) ListOutfitPhotos(ctx context.Context, outfitID uuid.UUID) ([]OutfitPhoto, error) {
	photos, err := s.store.ListOutfitPhotos(ctx, outfitID)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit photos: %w", err)
	}
	return photos, nil
}

func (s *OutfitService) DeleteOutfitPhoto(ctx context.Context, outfitID, photoID uuid.UUID) error {
	imageURL, err := s.store.DeleteOutfitPhoto(ctx, outfitID, photoID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrOutfitNotFound
		}
		return fmt.Errorf("failed to delete outfit photo: %w", err)
	}

	if s.photos != nil {
		if key, ok := strings.CutPrefix(imageURL, imageProxyURL("")); ok && key != "" {
			if err := s.photos.DeleteImage(ctx, key); err != nil {
				s.logger.WarnContext(ctx, "failed to delete outfit photo object", slog.String("key", key), slog.Any("error", err))
			}
		}
	}

	return nil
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

func (s *OutfitService) SuggestOutfit(ctx context.Context, tags []string) (ai.OutfitSuggestion, error) {
	s.logger.DebugContext(ctx, "ai outfit suggestion started", "tags", tags)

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
			OutdoorLayer: IsOutdoorLayer(item),
		}
	}

	weather := s.weatherSummary(ctx)
	s.logger.DebugContext(ctx, "ai generating outfit suggestion", "item_count", len(summaries), "tags", tags, "weather", weather)
	result, err := s.suggester.SuggestOutfit(ctx, ai.SuggestOutfitInput{Tags: tags, Items: summaries, Weather: weather})
	if err != nil {
		s.logger.WarnContext(ctx, "ai outfit suggestion failed", "error", err, "tags", tags)
		return ai.OutfitSuggestion{}, err
	}

	s.logger.DebugContext(ctx, "ai outfit suggestion complete", "suggested_items", len(result.Items))
	return result, nil
}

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

func (s *OutfitService) WithNamer(namer OutfitNamer) *OutfitService {
	s.namer = namer
	return s
}

func (s *OutfitService) withDefaultName(ctx context.Context, input CreateOutfitInput) (CreateOutfitInput, error) {
	if len(input.ItemIDs) == 0 {
		return input, ErrInvalidOutfit
	}
	tags, err := NormalizeTags(input.Tags)
	if err != nil {
		return input, err
	}
	input.Tags = tags
	input.Name = strings.TrimSpace(input.Name)
	if input.Name != "" {
		return input, nil
	}
	items, err := s.itemLister.ListItemsByID(ctx, input.ItemIDs)
	if err != nil {
		return input, fmt.Errorf("failed to list items for default name: %w", err)
	}
	input.Name = DefaultOutfitName(items)
	if input.Name == "" {
		return input, ErrInvalidOutfit
	}
	return input, nil
}

func DefaultOutfitName(items []Item) string {
	rank := func(item Item) int {
		if i := slices.Index(NameCategoryOrder, item.Category); i >= 0 {
			return i
		}
		return len(NameCategoryOrder)
	}
	sorted := slices.DeleteFunc(slices.Clone(items), IsOutdoorLayer)
	if len(sorted) == 0 {
		sorted = slices.Clone(items)
	}
	slices.SortStableFunc(sorted, func(a, b Item) int { return cmp.Compare(rank(a), rank(b)) })

	names := make([]string, 0, 2)
	for _, item := range sorted[:min(len(sorted), 2)] {
		names = append(names, item.Name)
	}
	return strings.Join(names, " + ")
}

func (s *OutfitService) NameOutfit(ctx context.Context, itemIDs []uuid.UUID) (ai.OutfitName, bool, error) {
	items, err := s.itemLister.ListItemsByID(ctx, itemIDs)
	if err != nil {
		return ai.OutfitName{}, false, fmt.Errorf("failed to list items for naming: %w", err)
	}
	if len(items) == 0 {
		return ai.OutfitName{}, false, ErrNoItemsSelected
	}

	fallback := ai.OutfitName{Name: DefaultOutfitName(items)}
	if s.namer == nil {
		return fallback, false, nil
	}

	summaries := make([]ai.ItemSummary, len(items))
	for i, item := range items {
		summaries[i] = ai.ItemSummary{ID: item.ID.String(), Name: item.Name, Category: item.Category, Color: item.Color}
	}

	ctx, cancel := context.WithTimeout(ctx, nameOutfitTimeout)
	defer cancel()
	name, err := s.namer.NameOutfit(ctx, summaries)
	if err != nil {
		s.logger.WarnContext(ctx, "ai outfit naming failed, using fallback", slog.Any("error", err))
		return fallback, false, nil
	}
	return name, true, nil
}

func (s *OutfitService) getOutfitItems(ctx context.Context, outfitID uuid.UUID) ([]Item, error) {
	return s.store.GetOutfitItems(ctx, outfitID)
}
