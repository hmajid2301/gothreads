package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/store/db"
)

var (
	ErrOutfitNotFound  = errors.New("outfit not found")
	ErrInvalidOutfit   = errors.New("invalid outfit data")
	ErrNoItemsSelected = errors.New("no items selected")
	ErrOutfitNotDraft  = errors.New("outfit is not a draft")
	ErrNoOtherOutfit   = errors.New("no other saved outfit")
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

type OutfitSort string

const (
	SortLongestWorn OutfitSort = "longest"
	SortMostWorn    OutfitSort = "worn"
	SortNewest      OutfitSort = "newest"
	SortBestMatch   OutfitSort = "match"
)

type OutfitFilter struct {
	Tags          []string
	Q             string
	Favourite     bool
	Season        string
	SeasonNow     string
	Swatch        string
	Formality     string
	NotWornLately bool
	NeverWorn     bool
	HasPhoto      bool
	Sort          OutfitSort
	Ratings       bool
	Archived      *bool
	Collection    *uuid.UUID
	SearchTags    bool
	AllTags       bool
	Saved         OutfitSaved
}

type OutfitSaved int

const (
	OutfitsSaved OutfitSaved = iota
	OutfitsUnsaved
	OutfitsSavedAndUnsaved
)

func savedParam(saved OutfitSaved) *bool {
	switch saved {
	case OutfitsUnsaved:
		return new(false)
	case OutfitsSavedAndUnsaved:
		return nil
	default:
		return new(true)
	}
}

func (f OutfitFilter) Active() bool {
	return f.Collection != nil || len(f.Tags) > 0 || f.Q != "" || f.Favourite || f.Season != "" || f.SeasonNow != "" ||
		f.Swatch != "" || f.Formality != "" || f.NotWornLately || f.NeverWorn || f.HasPhoto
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
	NameOutfit(ctx context.Context, in ai.NameOutfitInput) (ai.OutfitName, error)
}

type OutfitRater interface {
	RateOutfit(ctx context.Context, in ai.RateOutfitInput) (ai.OutfitRating, error)
}

type OutfitService struct {
	logger     *slog.Logger
	queries    OutfitQueries
	drafts     OutfitDraftWriter
	editor     OutfitEditor
	itemLister ItemLister
	suggester  OutfitSuggester
	rater      OutfitRater
	jobs       OutfitJobStore
	dispatcher OutfitJobDispatcher
	weather    TodayWeather
	photos     ImageStorage
	namer      OutfitNamer
	minFit     MinFitReader
	taste      TastePrompter
	now        func() time.Time

	colourOverrides ColourOverrideStore
	ogCards         OGCardPurger
}

func (s *OutfitService) WithOGCards(purger OGCardPurger) *OutfitService {
	s.ogCards = purger
	return s
}

func (s *OutfitService) WithTaste(taste TastePrompter) *OutfitService {
	s.taste = taste
	return s
}

func (s *OutfitService) WithClock(now func() time.Time) *OutfitService {
	s.now = now
	return s
}

func (s *OutfitService) today(ctx context.Context) time.Time {
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	return clock.TodayAt(now(), clock.Location(ctx))
}

func OutfitUnavailable(items []Item, day, today time.Time) bool {
	return slices.ContainsFunc(items, func(item Item) bool { return Unavailable(item, day, today) })
}

func NewOutfitService(logger *slog.Logger, queries OutfitQueries, itemLister ItemLister, suggester OutfitSuggester, rater OutfitRater, jobs OutfitJobStore, dispatcher OutfitJobDispatcher) *OutfitService {
	return &OutfitService{
		logger:     logger,
		queries:    queries,
		itemLister: itemLister,
		suggester:  suggester,
		rater:      rater,
		jobs:       jobs,
		dispatcher: dispatcher,
	}
}

func (s *OutfitService) WithEditor(editor OutfitEditor) *OutfitService {
	s.editor = editor
	return s
}

func (s *OutfitService) WithDraftWriter(drafts OutfitDraftWriter) *OutfitService {
	s.drafts = drafts
	return s
}

func (s *OutfitService) WithMinFit(r MinFitReader) *OutfitService {
	s.minFit = r
	return s
}

func (s *OutfitService) minimumFit(ctx context.Context) FitLevel {
	if s.minFit == nil {
		return FitNone
	}
	level, err := s.minFit.MinFit(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to read minimum fit", slog.Any("error", err))
		return FitNone
	}
	return level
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
	ManualRating     *int
	AIRatingScore    *int
	AIRatingFeedback string
	ID               uuid.UUID
	Name             string
	Description      string
	Tags             []string
	Favourite        bool
	IsDraft          bool
	Unsaved          bool
	Reused           bool
	Archived         bool
	Seasons          []string
	Cover            string
	Items            []Item
	Photos           []OutfitPhoto
	CreatedAt        time.Time
	WornCount        int
	LastWorn         time.Time
	WornDates        []time.Time
	Occasions        []OccasionCount
	MatchedItemIDs   []uuid.UUID
}

type OutfitPhoto struct {
	ID        uuid.UUID
	ImageURL  string
	CreatedAt time.Time
}

type CreateOutfitInput struct {
	Name           string
	Description    string
	Tags           []string
	Seasons        []string
	ItemIDs        []uuid.UUID
	AllowDuplicate bool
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
	if !input.AllowDuplicate {
		existing, err := s.reusableOutfit(ctx, FindOutfitWithItemsInput{UserID: userID, ItemIDs: input.ItemIDs})
		if !errors.Is(err, ErrNotFound) {
			return existing, err
		}
	}

	row, err := s.queries.CreateOutfit(ctx, db.CreateOutfitParams{
		UserID:      userID,
		Name:        input.Name,
		Description: optionalStringParam(input.Description),
		Tags:        nonNilTags(input.Tags),
		Seasons:     NormalizeSeasons(input.Seasons),
		ItemIds:     input.ItemIDs,
	})
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to create outfit: %w", err)
	}

	outfit := outfitFromRow(db.Outfit(row))
	outfit.Tags = slices.Sorted(slices.Values(input.Tags))
	outfit.Items, err = s.getOutfitItems(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to get outfit items: %w", err)
	}

	return outfit, nil
}

func (s *OutfitService) UpdateOutfit(ctx context.Context, outfitID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	edit, err := s.EditOutfit(ctx, outfitID, input)
	return edit.Outfit, err
}

func (s *OutfitService) EditOutfit(ctx context.Context, outfitID uuid.UUID, input CreateOutfitInput) (OutfitEdit, error) {
	input, err := s.withDefaultName(ctx, input)
	if err != nil {
		return OutfitEdit{}, err
	}
	outfit, synced, err := s.saveOutfit(ctx, updateOutfitInput{ID: outfitID, Input: input})
	if err != nil {
		return OutfitEdit{}, err
	}
	return OutfitEdit{Outfit: outfit, WornDays: synced.Days, PreviousItemIDs: synced.PreviousItemIDs}, nil
}

func (s *OutfitService) RestoreOutfitItems(ctx context.Context, in RestoreOutfitItemsInput) (OutfitWornSync, error) {
	in.ItemIDs = nonNilUniqueIDs(in.ItemIDs)
	if len(in.ItemIDs) == 0 {
		return OutfitWornSync{}, ErrInvalidOutfit
	}
	if s.editor == nil {
		return OutfitWornSync{}, errors.New("outfit editor unavailable")
	}
	synced, err := s.editor.RestoreOutfitItems(ctx, in)
	if errors.Is(err, ErrNotFound) {
		return OutfitWornSync{}, ErrOutfitNotFound
	}
	if err != nil {
		return OutfitWornSync{}, fmt.Errorf("failed to restore outfit items: %w", err)
	}
	return synced, nil
}

func (s *OutfitService) CreateDraft(ctx context.Context, userID uuid.UUID, input CreateOutfitInput) (Outfit, error) {
	input, err := normalizeDraft(input)
	if err != nil {
		return Outfit{}, err
	}

	row, err := s.queries.CreateOutfit(ctx, db.CreateOutfitParams{
		UserID:      userID,
		Name:        input.Name,
		Description: optionalStringParam(input.Description),
		Tags:        nonNilTags(input.Tags),
		Seasons:     NormalizeSeasons(input.Seasons),
		ItemIds:     input.ItemIDs,
		IsDraft:     true,
	})
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to create outfit draft: %w", err)
	}

	outfit := outfitFromRow(db.Outfit(row))
	outfit.Tags = slices.Sorted(slices.Values(input.Tags))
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
	if !input.AllowDuplicate {
		owner := identity.GetFromContext(ctx).UserID
		existing, err := s.reusableOutfit(ctx, FindOutfitWithItemsInput{UserID: owner, ItemIDs: input.ItemIDs})
		if !errors.Is(err, ErrNotFound) {
			return existing, err
		}
	}
	return s.updateOutfit(ctx, updateOutfitInput{ID: outfitID, Input: input, OnlyDraft: true, Publish: true})
}

func (s *OutfitService) DeleteDraft(ctx context.Context, outfitID uuid.UUID) error {
	n, err := s.queries.DeleteOutfitDraft(ctx, outfitID)
	if err != nil {
		return fmt.Errorf("failed to delete outfit draft: %w", err)
	}
	if n == 0 {
		return ErrOutfitNotFound
	}
	return nil
}

func (s *OutfitService) ListDraftOutfits(ctx context.Context, limit int32) ([]Outfit, error) {
	rows, err := s.queries.ListDraftOutfits(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list draft outfits: %w", err)
	}
	if len(rows) == 0 {
		return []Outfit{}, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	tags, err := s.listOutfitTags(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list draft outfits: %w", err)
	}
	items, err := s.listItemsByOutfit(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to list draft outfits: %w", err)
	}
	outfits := make([]Outfit, len(rows))
	for i, row := range rows {
		outfit := outfitFromRow(row)
		outfit.Tags = tags[row.ID]
		outfit.Items = itemsFor(items, row.ID)
		outfits[i] = outfit
	}
	return outfits, nil
}

func (s *OutfitService) requireDraft(ctx context.Context, outfitID uuid.UUID) error {
	outfit, err := s.queries.GetOutfit(ctx, outfitID)
	if err != nil {
		if isRowNotFound(err) {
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
	outfit, _, err := s.saveOutfit(ctx, in)
	return outfit, err
}

func (s *OutfitService) saveOutfit(ctx context.Context, in updateOutfitInput) (Outfit, OutfitWornSync, error) {
	input := in.Input
	positions := make([]int32, len(input.ItemIDs))
	for i := range input.ItemIDs {
		positions[i] = int32(i)
	}
	params := db.UpdateOutfitParams{
		ID:          in.ID,
		Name:        input.Name,
		Description: optionalStringParam(input.Description),
		Tags:        nonNilTags(input.Tags),
		Seasons:     NormalizeSeasons(input.Seasons),
		ItemIds:     input.ItemIDs,
		Positions:   positions,
		OnlyDraft:   in.OnlyDraft,
		Publish:     in.Publish,
	}

	var row db.UpdateOutfitRow
	var synced OutfitWornSync
	var err error
	switch {
	case in.OnlyDraft && s.drafts == nil:
		return Outfit{}, OutfitWornSync{}, errors.New("outfit draft writer unavailable")
	case in.OnlyDraft:
		row, err = s.drafts.UpdateOutfitDraft(ctx, params)
	case s.editor != nil:
		row, synced, err = s.editor.EditOutfit(ctx, params)
	default:
		row, err = s.queries.UpdateOutfit(ctx, params)
	}
	if err != nil {
		if isRowNotFound(err) || errors.Is(err, ErrNotFound) {
			return Outfit{}, OutfitWornSync{}, ErrOutfitNotFound
		}
		return Outfit{}, OutfitWornSync{}, fmt.Errorf("failed to update outfit: %w", err)
	}

	outfit := outfitFromRow(db.Outfit(row))
	outfit.Tags = slices.Sorted(slices.Values(input.Tags))
	outfit.Items, err = s.getOutfitItems(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, OutfitWornSync{}, fmt.Errorf("failed to get outfit items: %w", err)
	}

	return outfit, synced, nil
}

func (s *OutfitService) ListOutfits(ctx context.Context) ([]Outfit, error) {
	return s.FilterOutfits(ctx, OutfitFilter{})
}

func (s *OutfitService) ListAllOutfits(ctx context.Context) ([]Outfit, error) {
	return s.FilterOutfits(ctx, OutfitFilter{Saved: OutfitsSavedAndUnsaved})
}

func (s *OutfitService) HasOutfits(ctx context.Context) (bool, error) {
	has, err := s.queries.HasOutfits(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to check for outfits: %w", err)
	}
	return has, nil
}

func (s *OutfitService) ListTagCounts(ctx context.Context) ([]TagCount, error) {
	rows, err := s.queries.ListTagCounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list tag counts: %w", err)
	}
	counts := make([]TagCount, len(rows))
	for i, row := range rows {
		counts[i] = TagCount{Tag: row.Tag, N: int(row.N)}
	}
	return counts, nil
}

func (s *OutfitService) FilterOutfits(ctx context.Context, filter OutfitFilter) ([]Outfit, error) {
	var tags []string
	if len(filter.Tags) > 0 {
		tags = filter.Tags
	}
	rows, err := s.queries.ListOutfits(ctx, db.ListOutfitsParams{
		Tags: tags, Favourite: filter.Favourite, Season: optionalStringParam(filter.Season),
		CollectionID: nullableUUID(filter.Collection), Saved: savedParam(filter.Saved),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfits: %w", err)
	}
	result, err := s.hydrateOutfits(ctx, rows)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfits: %w", err)
	}
	if err := s.attachOutfitWearStats(ctx, result); err != nil {
		return nil, err
	}

	// The store has already applied the tag, favourite, season and collection filters.
	rest := filter
	rest.Tags, rest.Favourite, rest.Season, rest.Collection = nil, false, "", nil
	m := s.newOutfitMatcher(ctx, rest, nil)
	result = slices.DeleteFunc(result, func(o Outfit) bool { return !m.matches(o) })
	for i := range result {
		_, result[i].MatchedItemIDs = m.query(result[i])
	}

	if filter.Ratings {
		if err := s.attachOutfitRatings(ctx, result); err != nil {
			return nil, err
		}
	}

	sortOutfitsFor(result, filter)

	return result, nil
}

func (s *OutfitService) attachOutfitWearStats(ctx context.Context, outfits []Outfit) error {
	stats, err := s.queries.ListOutfitWearStats(ctx)
	if err != nil {
		return fmt.Errorf("failed to list outfit wear stats: %w", err)
	}
	byID := make(map[uuid.UUID]db.ListOutfitWearStatsRow, len(stats))
	for _, row := range stats {
		byID[row.OutfitID] = row
	}
	for i := range outfits {
		if row, ok := byID[outfits[i].ID]; ok {
			outfits[i].WornCount = int(row.WornCount)
			if row.LastWorn.Valid {
				outfits[i].LastWorn = row.LastWorn.Time
			}
		}
	}
	return nil
}

func (s *OutfitService) ListOutfitsForItem(ctx context.Context, itemID uuid.UUID) ([]Outfit, error) {
	rows, err := s.queries.ListOutfitsForItem(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfits for item: %w", err)
	}
	outfits, err := s.hydrateOutfits(ctx, rows)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfits for item: %w", err)
	}
	statRows, err := s.queries.ListOutfitWearStats(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit wear stats: %w", err)
	}
	stats := make(map[uuid.UUID]db.ListOutfitWearStatsRow, len(statRows))
	for _, stat := range statRows {
		stats[stat.OutfitID] = stat
	}

	for i := range outfits {
		if stat, ok := stats[outfits[i].ID]; ok {
			outfits[i].WornCount = int(stat.WornCount)
			if stat.LastWorn.Valid {
				outfits[i].LastWorn = stat.LastWorn.Time
			}
		}
	}

	return outfits, nil
}

func (s *OutfitService) SearchOutfits(ctx context.Context, query string, limit int32) ([]Outfit, error) {
	terms := searchTerms(query)
	if len(terms) == 0 {
		return []Outfit{}, nil
	}
	rows, err := s.queries.SearchOutfits(ctx, db.SearchOutfitsParams{Terms: terms, RowLimit: limit})
	if err != nil {
		return nil, fmt.Errorf("failed to search outfits: %w", err)
	}
	outfits, err := s.hydrateOutfits(ctx, rows)
	if err != nil {
		return nil, fmt.Errorf("failed to search outfits: %w", err)
	}
	return outfits, nil
}

type NotWornLatelyInput struct {
	Cutoff time.Time
	Season string
	Limit  int
	Day    time.Time
}

func (s *OutfitService) ListNotWornLately(ctx context.Context, in NotWornLatelyInput) ([]Outfit, error) {
	outfits, err := s.ListOutfits(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfits not worn lately: %w", err)
	}

	today := s.today(ctx)
	day := in.Day
	if day.IsZero() {
		day = today
	}
	minimum := s.minimumFit(ctx)
	kept := make([]Outfit, 0, len(outfits))
	for _, outfit := range outfits {
		if outfit.IsDraft || outfit.Archived || OutfitBelowMinFit(outfit.Items, minimum) || OutfitUnavailable(outfit.Items, day, today) {
			continue
		}
		if len(outfit.Seasons) > 0 && !MatchesSeason(outfit.Seasons, in.Season) {
			continue
		}
		if !outfit.LastWorn.IsZero() && !outfit.LastWorn.Before(in.Cutoff) {
			continue
		}
		kept = append(kept, outfit)
	}

	sortOutfits(kept, SortLongestWorn)

	if in.Limit > 0 && len(kept) > in.Limit {
		kept = kept[:in.Limit]
	}
	return kept, nil
}

type OutfitSuggestion struct {
	Outfit Outfit
	Reason string
}

type SuggestOutfitsInput struct {
	Outfits      []Outfit
	Day          time.Time
	Season       string
	PrecipChance int
	Limit        int
}

func SuggestOutfits(in SuggestOutfitsInput) []OutfitSuggestion {
	if in.Limit <= 0 {
		return nil
	}
	day, precipChance, limit := in.Day, in.PrecipChance, in.Limit

	sorted := slices.DeleteFunc(slices.Clone(in.Outfits), func(o Outfit) bool { return !inSeason(o, in.Season) })
	slices.SortStableFunc(sorted, func(a, b Outfit) int {
		switch {
		case a.LastWorn.IsZero() && b.LastWorn.IsZero():
			return 0
		case a.LastWorn.IsZero():
			return -1
		case b.LastWorn.IsZero():
			return 1
		default:
			return a.LastWorn.Compare(b.LastWorn)
		}
	})
	rainy := precipChance >= rainPrecipThreshold
	slices.SortStableFunc(sorted, func(a, b Outfit) int {
		return cmp.Compare(outfitSnags(a, rainy), outfitSnags(b, rainy))
	})

	suggestions := make([]OutfitSuggestion, 0, len(sorted))
	promoted := -1
	if rainy {
		for i, outfit := range sorted {
			if reason, ok := rainReason(outfit); ok && outfitSnags(outfit, rainy) == 0 {
				promoted = i
				suggestions = append(suggestions, OutfitSuggestion{Outfit: outfit, Reason: reason})
				break
			}
		}
	}

	for i, outfit := range sorted {
		if i == promoted {
			continue
		}
		suggestions = append(suggestions, OutfitSuggestion{Outfit: outfit, Reason: wearReason(outfit, day)})
	}

	if limit < len(suggestions) {
		suggestions = suggestions[:limit]
	}
	return suggestions
}

func outfitSnags(o Outfit, rainy bool) int {
	snags := 0
	for _, item := range o.Items {
		if !item.InWash && item.Laundry.AtLimit() {
			snags++
		}
		if rainy && RainShy(item) {
			snags++
		}
	}
	return min(snags, 1)
}

func (s *OutfitService) SuggestForDay(ctx context.Context, day time.Time, precipChance int, limit int) ([]OutfitSuggestion, error) {
	return s.SuggestSavedForDay(ctx, SuggestForDayInput{Day: day, PrecipChance: precipChance, Limit: limit})
}

type SuggestForDayInput struct {
	Day          time.Time
	PrecipChance int
	Limit        int
	CollectionID *uuid.UUID
}

func (s *OutfitService) SuggestSavedForDay(ctx context.Context, in SuggestForDayInput) ([]OutfitSuggestion, error) {
	outfits, err := s.FilterOutfits(ctx, OutfitFilter{Collection: in.CollectionID})
	if err != nil {
		return nil, fmt.Errorf("failed to suggest outfits: %w", err)
	}
	minimum, today := s.minimumFit(ctx), s.today(ctx)
	outfits = slices.DeleteFunc(outfits, func(o Outfit) bool {
		return o.Archived || OutfitBelowMinFit(o.Items, minimum) || OutfitUnavailable(o.Items, in.Day, today)
	})
	return SuggestOutfits(SuggestOutfitsInput{
		Outfits: outfits, Day: in.Day, Season: SeasonAt(in.Day, s.homeLocation(ctx)), PrecipChance: in.PrecipChance, Limit: in.Limit,
	}), nil
}

func (s *OutfitService) homeLocation(ctx context.Context) *Location {
	if s.weather == nil {
		return nil
	}
	report, err := s.weather.Today(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "home location for outfit seasons unavailable", slog.Any("error", err))
		return nil
	}
	return report.Location
}

type NextSavedForDayInput struct {
	Day          time.Time
	PrecipChance int
	Current      uuid.UUID
}

var localOutfitDisclosure = AIDisclosure{
	Sends:   []string{"Nothing. Threads picks from your saved outfits without an AI provider."},
	NotSent: []string{"Your wardrobe, calendar and photos."},
	Local:   true,
}

func (s *OutfitService) NextSavedForDay(ctx context.Context, in NextSavedForDayInput) (Outfit, error) {
	ranked, err := s.SuggestSavedForDay(ctx, SuggestForDayInput{Day: in.Day, PrecipChance: in.PrecipChance, Limit: math.MaxInt})
	if err != nil {
		return Outfit{}, err
	}
	outfits := make([]Outfit, 0, len(ranked))
	for _, r := range ranked {
		o := r.Outfit
		// Today's entry counts as a wear, so rank the current outfit by its earlier wears.
		if o.ID == in.Current && !o.LastWorn.Before(in.Day) {
			if o.LastWorn, err = s.lastWornBefore(ctx, o.ID, in.Day); err != nil {
				return Outfit{}, err
			}
		}
		outfits = append(outfits, o)
	}
	ranked = SuggestOutfits(SuggestOutfitsInput{Outfits: outfits, Day: in.Day, PrecipChance: in.PrecipChance, Limit: len(outfits)})

	cur := slices.IndexFunc(ranked, func(r OutfitSuggestion) bool { return r.Outfit.ID == in.Current })
	for step := 1; step <= len(ranked); step++ {
		if next := ranked[(cur+step)%len(ranked)].Outfit; next.ID != in.Current {
			return next, nil
		}
	}
	return Outfit{}, ErrNoOtherOutfit
}

func (s *OutfitService) lastWornBefore(ctx context.Context, outfitID uuid.UUID, day time.Time) (time.Time, error) {
	dates, err := s.queries.ListOutfitWornDates(ctx, outfitID)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to list outfit worn dates: %w", err)
	}
	for _, d := range dates {
		if d.Valid && d.Time.Before(day) {
			return d.Time, nil
		}
	}
	return time.Time{}, nil
}

func sortOutfits(outfits []Outfit, sort OutfitSort) {
	switch sort {
	case SortMostWorn:
		slices.SortStableFunc(outfits, func(a, b Outfit) int { return cmp.Compare(b.WornCount, a.WornCount) })
	case SortNewest:
		slices.SortStableFunc(outfits, func(a, b Outfit) int { return b.CreatedAt.Compare(a.CreatedAt) })
	default:
		slices.SortStableFunc(outfits, func(a, b Outfit) int {
			switch {
			case a.LastWorn.IsZero() && b.LastWorn.IsZero():
				return 0
			case a.LastWorn.IsZero():
				return -1
			case b.LastWorn.IsZero():
				return 1
			default:
				return a.LastWorn.Compare(b.LastWorn)
			}
		})
	}
}

func (s *OutfitService) SetFavourite(ctx context.Context, outfitID uuid.UUID, favourite bool) (Outfit, error) {
	row, err := s.queries.SetOutfitFavourite(ctx, db.SetOutfitFavouriteParams{ID: outfitID, Favourite: favourite})
	if err != nil {
		if isRowNotFound(err) {
			return Outfit{}, ErrOutfitNotFound
		}
		return Outfit{}, fmt.Errorf("failed to set outfit favourite: %w", err)
	}
	outfit, err := s.outfitWithTags(ctx, row)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to set outfit favourite: %w", err)
	}
	return outfit, nil
}

func (s *OutfitService) GetOutfit(ctx context.Context, outfitID uuid.UUID) (Outfit, error) {
	row, err := s.queries.GetOutfit(ctx, outfitID)
	if err != nil {
		if isRowNotFound(err) {
			return Outfit{}, ErrOutfitNotFound
		}
		return Outfit{}, fmt.Errorf("failed to get outfit: %w", err)
	}
	outfit, err := s.outfitWithTags(ctx, row)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to get outfit: %w", err)
	}

	items, err := s.getOutfitItems(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("get outfit items: %w", err)
	}
	cover, err := s.getOutfitCover(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to get outfit cover: %w", err)
	}
	photos, err := s.ListOutfitPhotos(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, err
	}
	stats, err := s.queries.GetOutfitWearStats(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to get outfit wear stats: %w", err)
	}
	outfit.Items = items
	outfit.Archived = outfitArchived(items)
	outfit.Cover = cover
	outfit.Photos = photos
	occasionRows, err := s.queries.ListOutfitOccasionCounts(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to list outfit occasion counts: %w", err)
	}
	outfit.WornCount = int(stats.WornCount)
	outfit.LastWorn = stats.LastWorn.Time
	wornDates, err := s.queries.ListOutfitWornDates(ctx, outfit.ID)
	if err != nil {
		return Outfit{}, fmt.Errorf("failed to list outfit worn dates: %w", err)
	}
	for _, d := range wornDates {
		outfit.WornDates = append(outfit.WornDates, d.Time)
	}
	for _, r := range occasionRows {
		outfit.Occasions = append(outfit.Occasions, OccasionCount{
			Occasion: Occasion{ID: r.ID, Name: r.Name, Archived: r.ArchivedAt.Valid},
			Count:    int(r.WornCount),
		})
	}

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
	key := OutfitPhotoKey(outfitID, media.Extension)
	if err := s.photos.UploadImage(ctx, userID, processed, key, media.ContentType); err != nil {
		return OutfitPhoto{}, fmt.Errorf("failed to upload outfit photo: %w", err)
	}

	row, err := s.queries.CreateOutfitPhoto(ctx, db.CreateOutfitPhotoParams{OutfitID: outfitID, ImageUrl: imageProxyURL(key)})
	if err != nil {
		_ = s.photos.DeleteImage(ctx, key)
		if isRowNotFound(err) {
			err = ErrNotFound
		}
		return OutfitPhoto{}, fmt.Errorf("failed to save outfit photo: %w", err)
	}

	return OutfitPhoto{ID: row.ID, ImageURL: row.ImageUrl, CreatedAt: rowTimestamp(row.CreatedAt)}, nil
}

func (s *OutfitService) ListOutfitPhotos(ctx context.Context, outfitID uuid.UUID) ([]OutfitPhoto, error) {
	rows, err := s.queries.ListOutfitPhotos(ctx, outfitID)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit photos: %w", err)
	}
	photos := make([]OutfitPhoto, len(rows))
	for i, row := range rows {
		photos[i] = OutfitPhoto{ID: row.ID, ImageURL: row.ImageUrl, CreatedAt: rowTimestamp(row.CreatedAt)}
	}
	return photos, nil
}

func (s *OutfitService) DeleteOutfitPhoto(ctx context.Context, outfitID, photoID uuid.UUID) error {
	imageURL, err := s.queries.DeleteOutfitPhoto(ctx, db.DeleteOutfitPhotoParams{ID: photoID, OutfitID: outfitID})
	if err != nil {
		if isRowNotFound(err) {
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
	purgeOGCards(ctx, s.logger, s.ogCards, identity.GetFromContext(ctx).UserID)

	return nil
}

func (s *OutfitService) DeleteOutfit(ctx context.Context, outfitID uuid.UUID) error {
	n, err := s.queries.DeleteUnwornOutfit(ctx, outfitID)
	if err != nil {
		return fmt.Errorf("failed to delete outfit: %w", err)
	}
	if n == 0 {
		worn, err := s.queries.OutfitHasWornDays(ctx, outfitID)
		if err != nil {
			return fmt.Errorf("failed to check outfit wears: %w", err)
		}
		if worn {
			return ErrOutfitWorn
		}
		return ErrOutfitNotFound
	}
	purgeOGCards(ctx, s.logger, s.ogCards, identity.GetFromContext(ctx).UserID)
	return nil
}

func (s *OutfitService) ListItemsForBuilder(ctx context.Context) ([]Item, error) {
	items, err := s.itemLister.ListItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("list items for builder: %w", err)
	}
	return items, nil
}

var outfitSuggestDisclosure = AIDisclosure{
	Sends:   []string{"Wardrobe item details, selected pieces, saved outfit examples, and any supplied tags, styling brief or weather context.", tasteSends},
	NotSent: []string{"Wardrobe covers, fit photos, outfit photos and calendar photos."},
}

func (s *OutfitService) SuggestOutfit(ctx context.Context, req SuggestOutfitRequest) (ai.OutfitSuggestion, error) {
	s.logger.DebugContext(ctx, "ai outfit suggestion started", "tags", req.Tags, "keep_count", len(req.KeepItemIDs), "category", req.Category)

	items, err := s.itemLister.ListItems(ctx)
	if err != nil {
		return ai.OutfitSuggestion{}, fmt.Errorf("list items for suggestion: %w", err)
	}

	var kept []Item
	if keepIDs := UniqueIDs(req.KeepItemIDs); len(keepIDs) > 0 {
		kept, err = s.itemLister.ListItemsByID(ctx, keepIDs)
		if err != nil {
			return ai.OutfitSuggestion{}, fmt.Errorf("failed to list kept items for suggestion: %w", err)
		}
	}
	owner := identity.GetFromContext(ctx).UserID
	kept = slices.DeleteFunc(slices.Clone(kept), func(item Item) bool { return item.Archived || (owner != uuid.Nil && item.UserID != owner) })
	today := s.today(ctx)
	day := req.Day
	if day.IsZero() {
		day = today
	}
	keptIDs := make(map[string]bool, len(kept))
	keep := make([]ai.ItemSummary, len(kept))
	allowed := make([]uuid.UUID, 0, len(kept)+len(items))
	for i, item := range kept {
		keptIDs[item.ID.String()] = true
		keep[i] = suggestionSummary(item)
		keep[i].Away = Unavailable(item, day, today)
		if !item.IsDraft {
			allowed = append(allowed, item.ID)
		}
	}

	var only map[uuid.UUID]bool
	if req.OnlyItemIDs != nil {
		only = make(map[uuid.UUID]bool, len(req.OnlyItemIDs))
		for _, id := range req.OnlyItemIDs {
			only[id] = true
		}
	}
	minimum := s.minimumFit(ctx)
	summaries := make([]ai.ItemSummary, 0, len(items))
	candidates := make(map[string]Item)
	for _, item := range items {
		id := item.ID.String()
		if keptIDs[id] || item.Archived || item.IsDraft || (owner != uuid.Nil && item.UserID != owner) || ItemBelowMinFit(item, minimum) || only != nil && !only[item.ID] || Unavailable(item, day, today) {
			continue
		}
		if req.Category != "" && OutfitItemRow(item) != req.Category {
			continue
		}
		if _, ok := candidates[id]; ok {
			continue
		}
		candidates[id] = item
		allowed = append(allowed, item.ID)
		summaries = append(summaries, suggestionSummary(item))
	}

	weather := s.suggestionWeather(ctx)
	if req.Weather != "" {
		weather.Summary = req.Weather
	}
	if req.Season != "" {
		weather.Season = req.Season
	}
	preferSuggestionSeason(summaries, weather.Season)
	in := ai.SuggestOutfitInput{Tags: req.Tags, Items: summaries, Weather: weather.Summary, CurrentSeason: weather.Season, Keep: keep, Category: req.Category, Brief: req.Brief, Context: req.Context, Taste: promptTaste(ctx, s.taste)}
	if req.Category == "" && only == nil {
		in.SavedLooks = s.savedSuggestionLooks(ctx, db.ListSuggestionLooksParams{Owner: owner, AllowedItemIds: allowed, Season: weather.Season, Tags: req.Tags})
	}
	s.logger.DebugContext(ctx, "ai generating outfit suggestion", "item_count", len(summaries), "saved_look_count", len(in.SavedLooks))
	result, err := s.suggester.SuggestOutfit(ctx, in)
	if err != nil {
		s.logger.WarnContext(ctx, "ai outfit suggestion failed", "tags", req.Tags)
		return ai.OutfitSuggestion{}, err
	}

	result.Items = resolveSuggestedItems(result.Items, suggestionCandidates{Items: candidates, One: req.Category != ""})
	if len(kept) > 0 {
		result.Items = withKeptItems(kept, keptIDs, result.Items)
	}

	s.logger.DebugContext(ctx, "ai outfit suggestion complete", "suggested_items", len(result.Items))
	return result, nil
}

func OutfitItemRow(item Item) string {
	if IsOutdoorLayer(item) {
		if item.Category == "Accessories" {
			return ai.OutdoorAccessoriesCategory
		}
		return ai.OutdoorCategory
	}
	return item.Category
}

func suggestionSummary(item Item) ai.ItemSummary {
	return ai.ItemSummary{
		ID:           item.ID.String(),
		Name:         item.Name,
		Category:     item.Category,
		Color:        item.Color,
		Seasons:      item.Seasons,
		OutdoorLayer: IsOutdoorLayer(item),
		Suit:         IsSuit(item),
		Formality:    item.Formality,
	}
}

func outfitNameItem(item Item) ai.OutfitNameItem {
	return ai.OutfitNameItem{
		Name:          item.Name,
		Category:      item.Category,
		Color:         item.Color,
		Brand:         item.Brand,
		Description:   item.Description,
		Materials:     FormatMaterials(item.Materials),
		Seasons:       item.Seasons,
		AccessoryType: item.AccessoryType,
		OuterwearType: item.OuterwearType,
		OutdoorLayer:  IsOutdoorLayer(item),
	}
}

func UniqueIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func withKeptItems(kept []Item, keptIDs map[string]bool, suggested []ai.SuggestedItem) []ai.SuggestedItem {
	out := make([]ai.SuggestedItem, 0, len(kept)+len(suggested))
	for _, item := range kept {
		out = append(out, ai.SuggestedItem{ID: item.ID.String(), Name: item.Name, Category: item.Category, ImageURL: item.ImageURL})
	}
	for _, item := range suggested {
		if keptIDs[item.ID] {
			continue
		}
		out = append(out, item)
	}
	return out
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
	result, err := s.rater.RateOutfit(ctx, ai.RateOutfitInput{Items: summaries})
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

type NameOutfitInput struct {
	OutfitID uuid.UUID
	ItemIDs  []uuid.UUID
	Current  string
}

func (s *OutfitService) NameOutfit(ctx context.Context, in NameOutfitInput) (ai.OutfitName, bool, error) {
	owner := identity.GetFromContext(ctx).UserID
	if in.OutfitID != uuid.Nil {
		if err := s.checkRatingOutfitOwner(ctx, owner, in.OutfitID); err != nil {
			return ai.OutfitName{}, false, err
		}
	}
	items, err := s.itemLister.ListItemsByID(ctx, in.ItemIDs)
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

	summaries := make([]ai.OutfitNameItem, len(items))
	for i, item := range items {
		summaries[i] = outfitNameItem(item)
	}

	if len(items) != len(in.ItemIDs) {
		return ai.OutfitName{}, false, ErrItemNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, nameOutfitTimeout)
	defer cancel()
	request := ai.NameOutfitInput{Items: summaries, Current: in.Current}
	visionCtx, stopVision := context.WithTimeout(ctx, 4*time.Second)
	request.Photos = s.namingPhotos(visionCtx, namingPhotoSelection{Owner: owner, OutfitID: in.OutfitID, Items: items})
	if len(request.Photos) > 0 {
		name, err := s.namer.NameOutfit(visionCtx, request)
		if err == nil {
			stopVision()
			return name, true, nil
		}
	}
	stopVision()
	if ctx.Err() != nil {
		return fallback, false, nil
	}
	request.Photos = nil
	name, err := s.namer.NameOutfit(ctx, request)
	if err != nil {
		s.logger.WarnContext(ctx, "ai outfit naming failed, using fallback")
		return fallback, false, nil
	}
	return name, true, nil
}
