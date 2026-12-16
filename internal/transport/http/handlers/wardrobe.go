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

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/pages"
)

type WardrobeService interface {
	ListItems(ctx context.Context) ([]service.Item, error)
	ListArchivedItems(ctx context.Context) ([]service.Item, error)
	SearchItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error)
	ListItemFilterValues(ctx context.Context) (service.ItemFilterValues, error)
	ListRecentItemUploads(ctx context.Context, userID uuid.UUID, limit int32) ([]service.ItemUpload, error)
}

type OutfitLister interface {
	ListOutfits(ctx context.Context) ([]service.Outfit, error)
	ListDraftOutfits(ctx context.Context, limit int32) ([]service.Outfit, error)
	ListNotWornLately(ctx context.Context, cutoff time.Time, season string, limit int) ([]service.Outfit, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
}

type LastWornLister interface {
	ListLastWornDates(ctx context.Context) (map[uuid.UUID]time.Time, error)
}

type WardrobeHandler struct {
	logger       *slog.Logger
	service      WardrobeService
	outfitLister OutfitLister
	calendar     CalendarService
	lastWorn     LastWornLister
	weather      service.TodayWeather
}

type NewWardrobeHandlerInput struct {
	Logger   *slog.Logger
	Service  WardrobeService
	Outfits  OutfitLister
	Calendar CalendarService
	LastWorn LastWornLister
	Weather  service.TodayWeather
}

func NewWardrobeHandler(input NewWardrobeHandlerInput) *WardrobeHandler {
	return &WardrobeHandler{
		logger:       input.Logger,
		service:      input.Service,
		outfitLister: input.Outfits,
		calendar:     input.Calendar,
		lastWorn:     input.LastWorn,
		weather:      input.Weather,
	}
}

func (h *WardrobeHandler) ShowWardrobe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)
	if r.URL.Query().Get("upload") == "1" {
		http.Redirect(w, r, "/items/new", http.StatusSeeOther)
		return
	}

	active, err := h.service.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	archived, err := h.service.ListArchivedItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list archived items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	filter := wardrobeFilter(r)
	items := active
	if filter.Archived {
		items = archived
	}
	if filter.Active() {
		items, err = h.service.SearchItems(ctx, filter)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to search items", slog.Any("error", err))
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if filter.Due {
			items = service.DueForWash(items, len(items))
		}
	}

	uploads, err := h.service.ListRecentItemUploads(ctx, user.UserID, 20)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list item uploads", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	filterValues, err := h.service.ListItemFilterValues(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list item filter values", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.Wardrobe(pages.WardrobeView{
		Items: items, Uploads: uploads, ShowArchived: filter.Archived, ArchivedCount: len(archived),
		Filter: filter, FilterValues: filterValues,
	})).ServeHTTP(w, r)
}

func wardrobeFilter(r *http.Request) service.ItemFilter {
	q := r.URL.Query()
	filter := service.ItemFilter{
		Query:      strings.TrimSpace(q.Get("q")),
		Category:   strings.TrimSpace(q.Get("category")),
		Brand:      strings.TrimSpace(q.Get("brand")),
		Color:      strings.TrimSpace(q.Get("color")),
		Material:   strings.TrimSpace(q.Get("material")),
		Archived:   q.Get("archived") == "1",
		Due:        q.Get("due") == "1",
		Favourite:  q.Get("fav") == "1",
		Season:     wardrobeSeason(q.Get("season")),
		DraftsOnly: q.Get("filter") == "drafts",
	}
	if size, ok := service.ParseSizeKey(strings.TrimSpace(q.Get("size"))); ok {
		filter.Size = &size
	}
	return filter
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

	outfits, err := h.outfitLister.ListOutfits(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits", slog.Any("error", err))
		outfits = nil
	}

	report, err := h.weather.Today(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get today's weather", slog.Any("error", err))
		report = service.WeatherReport{}
	}

	today := todayUTC()
	season := ""
	if report.Location != nil {
		season = service.CurrentSeason(today, report.Location.Latitude)
	}

	notWorn, err := h.outfitLister.ListNotWornLately(ctx, today.AddDate(0, 0, -service.NotWornDays), season, homeAlternativeCandidates)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits not worn lately", slog.Any("error", err))
		notWorn = nil
	}

	precip := 0
	if report.Weather != nil {
		precip = report.Weather.PrecipChance
	}
	alternatives := service.HomeAlternatives(notWorn, today, precip, 3)

	day, err := h.calendar.GetDay(ctx, today)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get today's outfit", slog.Any("error", err))
		day = nil
	}
	wornCount := 0
	if day != nil {
		worn, err := h.outfitLister.GetOutfit(ctx, day.OutfitID)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to get worn outfit", slog.Any("error", err))
		} else {
			wornCount = worn.WornCount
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
	lastWorn, err := h.lastWorn.ListLastWornDates(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list last worn dates", slog.Any("error", err))
	} else if stale := len(service.NotWornSince(service.InSeason(items, season), lastWorn, today.AddDate(0, 0, -service.NotWornDays), len(items))); stale > 0 {
		chips = append(chips, pages.HomeChip{Label: fmt.Sprintf("👕 %d not worn lately", stale), Href: "/wardrobe?notworn=1"})
	}

	view := pages.HomeView{
		Today:        today,
		Day:          day,
		WornCount:    wornCount,
		Weather:      report,
		Alternatives: alternatives,
		Chips:        chips,
		HasOutfits:   len(outfits) > 0,
	}

	templ.Handler(pages.Home(view)).ServeHTTP(w, r)
}
