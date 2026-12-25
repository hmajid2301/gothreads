package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"golang.org/x/sync/errgroup"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/pages"
)

type WardrobeService interface {
	ListItems(ctx context.Context) ([]service.Item, error)
	ListArchivedItems(ctx context.Context) ([]service.Item, error)
	FacetCounts(ctx context.Context) (service.FacetCounts, error)
	CountArchivedByDestination(ctx context.Context) (map[string]int, error)
	SearchItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error)
	ListItemFilterValues(ctx context.Context) (service.ItemFilterValues, error)
}

type OutfitLister interface {
	HasOutfits(ctx context.Context) (bool, error)
	ListDraftOutfits(ctx context.Context, limit int32) ([]service.Outfit, error)
	ListNotWornLately(ctx context.Context, in service.NotWornLatelyInput) ([]service.Outfit, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
}

type FormalityCounter interface {
	MissingFormalityCount(ctx context.Context) (int, error)
}

type HomeRepairLister interface {
	ListRepairs(ctx context.Context, filter service.RepairFilter) ([]service.Repair, error)
}

type CollectionLister interface {
	List(ctx context.Context, season string) ([]service.Collection, error)
}

type LastWornLister interface {
	ListLastWornDates(ctx context.Context) (map[uuid.UUID]time.Time, error)
}

type HomeSentencePrefs interface {
	HomeSentenceOpen(ctx context.Context) (bool, error)
}

type WardrobeHandler struct {
	logger       *slog.Logger
	service      WardrobeService
	outfitLister OutfitLister
	calendar     CalendarService
	lastWorn     LastWornLister
	weather      service.TodayWeather
	trips        HomeTrips
	formality    FormalityCounter
	repairs      HomeRepairLister
	collections  CollectionLister
	homePrefs    HomeSentencePrefs
}

type NewWardrobeHandlerInput struct {
	Logger      *slog.Logger
	Service     WardrobeService
	Outfits     OutfitLister
	Calendar    CalendarService
	LastWorn    LastWornLister
	Weather     service.TodayWeather
	Trips       HomeTrips
	Formality   FormalityCounter
	Repairs     HomeRepairLister
	Collections CollectionLister
	HomePrefs   HomeSentencePrefs
}

func NewWardrobeHandler(input NewWardrobeHandlerInput) *WardrobeHandler {
	return &WardrobeHandler{
		logger:       input.Logger,
		service:      input.Service,
		outfitLister: input.Outfits,
		calendar:     input.Calendar,
		lastWorn:     input.LastWorn,
		weather:      input.Weather,
		trips:        input.Trips,
		formality:    input.Formality,
		repairs:      input.Repairs,
		collections:  input.Collections,
		homePrefs:    input.HomePrefs,
	}
}

func (h *WardrobeHandler) ShowWardrobe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.URL.Query().Get("upload") == "1" {
		http.Redirect(w, r, "/items/new", http.StatusSeeOther)
		return
	}

	filter := wardrobeFilter(r)

	var (
		items        []service.Item
		counts       service.FacetCounts
		filterValues service.ItemFilterValues
		collections  []service.Collection
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		got, err := h.wardrobeItems(gctx, filter)
		items = got
		if err != nil {
			return fmt.Errorf("failed to load wardrobe items: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		got, err := h.service.FacetCounts(gctx)
		counts = got
		if err != nil {
			return fmt.Errorf("failed to count wardrobe facets: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		got, err := h.service.ListItemFilterValues(gctx)
		filterValues = got
		if err != nil {
			return fmt.Errorf("failed to list item filter values: %w", err)
		}
		return nil
	})
	if h.collections != nil {
		g.Go(func() error {
			got, err := h.collections.List(gctx, "")
			collections = got
			if err != nil {
				return fmt.Errorf("failed to list collections: %w", err)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		h.logger.ErrorContext(ctx, "failed to load wardrobe", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	var destCounts map[string]int
	if filter.Archived {
		got, err := h.service.CountArchivedByDestination(ctx)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to count archived items by destination", slog.Any("error", err))
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		destCounts = got
	}

	missingFormality := 0
	if h.formality != nil && !filter.Active() && !filter.Archived {
		count, err := h.formality.MissingFormalityCount(ctx)
		missingFormality = count
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to count items missing formality", slog.Any("error", err))
			missingFormality = 0
		}
	}

	templ.Handler(pages.Wardrobe(pages.WardrobeView{
		Items: items, ShowArchived: filter.Archived, Counts: counts,
		Filter: filter, FilterValues: filterValues, DestinationCounts: destCounts,
		MissingFormality: missingFormality,
		Collections:      collections,
	})).ServeHTTP(w, r)
}

func (h *WardrobeHandler) wardrobeItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error) {
	items, lastWorn, err := h.filteredItems(ctx, filter)
	if err != nil {
		return nil, err
	}
	items = service.GroupCopies(items)
	if (filter.Due || filter.NotWorn) && filter.Sort == service.DefaultItemSort(filter.Query) {
		return items, nil
	}
	if filter.Sort == service.ItemSortLongestUnworn && lastWorn == nil {
		lastWorn, err = h.lastWorn.ListLastWornDates(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list last worn dates: %w", err)
		}
	}
	return service.SortItems(service.SortItemsInput{Items: items, Sort: filter.Sort, LastWorn: lastWorn}), nil
}

func (h *WardrobeHandler) filteredItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, map[uuid.UUID]time.Time, error) {
	switch {
	case filter.Active():
		items, err := h.service.SearchItems(ctx, filter)
		if err != nil {
			return nil, nil, err
		}
		if filter.Due {
			items = service.DueForWash(items, len(items))
		}
		if !filter.NotWorn {
			return items, nil, nil
		}
		lastWorn, err := h.lastWorn.ListLastWornDates(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to list last worn dates: %w", err)
		}
		return service.NotWornSince(items, lastWorn, clock.Today(ctx).AddDate(0, 0, -service.NotWornDays), len(items)), lastWorn, nil
	case filter.Archived:
		items, err := h.service.ListArchivedItems(ctx)
		return items, nil, err
	default:
		items, err := h.service.ListItems(ctx)
		return items, nil, err
	}
}

func wardrobeFilter(r *http.Request) service.ItemFilter {
	q := r.URL.Query()
	filter := service.ItemFilter{
		Query:      strings.TrimSpace(q.Get("q")),
		Category:   strings.TrimSpace(q.Get("category")),
		Brand:      strings.TrimSpace(q.Get("brand")),
		Color:      strings.TrimSpace(q.Get("color")),
		Swatch:     strings.TrimSpace(q.Get("swatch")),
		Material:   strings.TrimSpace(q.Get("material")),
		Archived:   q.Get("archived") == "1",
		Due:        q.Get("due") == "1",
		NotWorn:    q.Get("notworn") == "1",
		Favourite:  q.Get("fav") == "1",
		Season:     wardrobeSeason(q.Get("season")),
		DraftsOnly: q.Get("filter") == "drafts",
		InWash:     q.Get("wash") == "1",
		AtRepair:   q.Get("repair") == "1",
	}
	filter.Sort = parseItemSort(q.Get("sort"), filter.Query)
	if fit, ok := service.ParseFitFilter(q.Get("fit")); ok {
		filter.Fit = fit
	}
	if id := uuid.FromStringOrNil(q.Get("collection")); id != uuid.Nil {
		filter.Collection = &id
	}
	if raw := strings.TrimSpace(q.Get("formality")); raw == "none" {
		filter.Formality = raw
	} else if v, ok := service.ParseFormality(raw); ok {
		filter.Formality = v
	}
	if v, ok := service.ParsePattern(strings.TrimSpace(q.Get("pattern"))); ok {
		filter.Pattern = v
	}
	if size, ok := service.ParseSizeKey(strings.TrimSpace(q.Get("size"))); ok {
		filter.Size = &size
	}
	if dest := q.Get("dest"); filter.Archived && (dest == service.ArchiveNone || service.ArchiveDestinationLabel(dest) != "") {
		filter.Destination = dest
	}
	return filter
}

func parseItemSort(value, query string) service.ItemSort {
	switch sort := service.ItemSort(value); sort {
	case service.ItemSortCategory, service.ItemSortNewest, service.ItemSortLeastWorn, service.ItemSortMostWorn, service.ItemSortLongestUnworn:
		return sort
	case service.ItemSortBest:
		if query != "" {
			return sort
		}
	}
	return service.DefaultItemSort(query)
}

func wardrobeSeason(value string) string {
	season, ok := service.ParseSeason(value)
	if !ok {
		return ""
	}
	return season
}

const homeAlternativeCandidates = 20

func draftItems(items []service.Item, limit int) []service.Item {
	var out []service.Item
	for _, item := range items {
		if len(out) == limit {
			break
		}
		if item.IsDraft {
			out = append(out, item)
		}
	}
	return out
}

func (h *WardrobeHandler) ShowHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	items, err := h.service.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	hasOutfits, err := h.outfitLister.HasOutfits(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to check for outfits", slog.Any("error", err))
	}

	report, err := h.weather.Today(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get today's weather", slog.Any("error", err))
		report = service.WeatherReport{}
	}

	today := clock.Today(ctx)
	season := ""
	if report.Location != nil {
		season = service.CurrentSeason(today, report.Location.Latitude)
	}

	notWorn, err := h.outfitLister.ListNotWornLately(ctx, service.NotWornLatelyInput{Cutoff: today.AddDate(0, 0, -service.NotWornDays), Season: season, Limit: homeAlternativeCandidates, Day: today})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits not worn lately", slog.Any("error", err))
		notWorn = nil
	}

	precip := 0
	if report.Weather != nil {
		precip = report.Weather.PrecipChance
	}
	alternatives := service.HomeAlternatives(notWorn, today, precip, 3)

	weekStart := service.WeekStart(today)
	entries, err := h.calendar.ListRange(ctx, weekStart, weekStart.AddDate(0, 0, 6))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list this week's outfits", slog.Any("error", err))
		entries = nil
	}
	week := service.WeekOf(today, entries)
	var day *service.OutfitDay
	for _, wd := range week {
		if wd.Day.Equal(today) && len(wd.Entries) > 0 {
			day = &wd.Entries[0]
		}
	}
	wornCount := 0
	var outfitItemIDs []uuid.UUID
	if day != nil {
		worn, err := h.outfitLister.GetOutfit(ctx, day.OutfitID)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to get worn outfit", slog.Any("error", err))
		} else {
			wornCount = worn.WornCount
			for _, item := range worn.Items {
				outfitItemIDs = append(outfitItemIDs, item.ID)
			}
		}
	}

	var chips []pages.HomeChip
	if wash := len(service.DueForWash(items, len(items))); wash > 0 {
		chips = append(chips, pages.HomeChip{Label: fmt.Sprintf("🫧 %d to wash", wash), Href: "/wardrobe?due=1"})
	}
	if drafts := len(draftItems(items, len(items))); drafts > 0 {
		label := fmt.Sprintf("🧺 %d drafts", drafts)
		if drafts == 1 {
			label = "🧺 1 draft"
		}
		chips = append(chips, pages.HomeChip{Label: label, Href: "/wardrobe?filter=drafts"})
	}
	lastWorn, lastWornErr := h.lastWorn.ListLastWornDates(ctx)
	if lastWornErr != nil {
		h.logger.ErrorContext(ctx, "failed to list last worn dates", slog.Any("error", lastWornErr))
	} else if stale := len(service.NotWornSince(service.InSeason(items, season), lastWorn, today.AddDate(0, 0, -service.NotWornDays), len(items))); stale > 0 {
		chips = append(chips, pages.HomeChip{Label: fmt.Sprintf("👕 %d not worn lately", stale), Href: "/wardrobe?notworn=1"})
	}

	var tripWash *service.TripWashPrompt
	if h.trips != nil {
		tripWash, err = h.trips.WashPrompt(ctx, auth.GetFromContext(ctx).UserID, today)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to load trip wash prompt", slog.Any("error", err))
			tripWash = nil
		}
	}

	pastPlans, err := h.calendar.PastPlans(ctx, today)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list past plans", slog.Any("error", err))
		pastPlans = nil
	}

	repairs := h.homeRepairs(ctx, today)
	if repairs != nil && len(repairs.Away) > 0 {
		chips = append(chips, pages.HomeChip{Label: fmt.Sprintf("🧵 %d at repair", len(repairs.Away)), Href: "/repairs"})
	}

	sentence := service.BuildHomeSentence(service.HomeSentenceInput{
		Today: today, Weather: report, Day: day, HasOutfits: hasOutfits, Items: items, LastWorn: lastWorn,
	})
	if lastWornErr != nil {
		sentence.NotWorn = nil
	}

	view := pages.HomeView{
		Sentence:     sentence,
		SentenceOpen: h.homeSentenceOpen(ctx),
		TripWash:     tripWash,
		PastPlans:    pastPlans,
		Repairs:      repairs,
		Today:        today,
		Day:          day,
		Week:         week,
		WornCount:    wornCount,
		OutfitItemIDs: outfitItemIDs,
		Weather:      report,
		Alternatives: alternatives,
		Chips:        chips,
		HasOutfits:   hasOutfits,
	}

	templ.Handler(pages.Home(view)).ServeHTTP(w, r)
}

func (h *WardrobeHandler) homeSentenceOpen(ctx context.Context) bool {
	if h.homePrefs == nil {
		return true
	}
	open, err := h.homePrefs.HomeSentenceOpen(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get home sentence state", slog.Any("error", err))
		return true
	}
	return open
}

func (h *WardrobeHandler) homeRepairs(ctx context.Context, today time.Time) *pages.HomeRepairs {
	if h.repairs == nil {
		return nil
	}
	open := true
	repairs, err := h.repairs.ListRepairs(ctx, service.RepairFilter{Open: &open})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list open repairs", slog.Any("error", err))
		return nil
	}
	if len(repairs) == 0 {
		return nil
	}
	out := &pages.HomeRepairs{Away: repairs}
	for _, r := range repairs {
		if r.Overdue(today) {
			out.Overdue = append(out.Overdue, r)
		}
	}
	return out
}
