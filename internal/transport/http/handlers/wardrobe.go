package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/components"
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
}

type NewWardrobeHandlerInput struct {
	Logger   *slog.Logger
	Service  WardrobeService
	Outfits  OutfitLister
	Calendar CalendarService
	LastWorn LastWornLister
}

func NewWardrobeHandler(input NewWardrobeHandlerInput) *WardrobeHandler {
	return &WardrobeHandler{
		logger:       input.Logger,
		service:      input.Service,
		outfitLister: input.Outfits,
		calendar:     input.Calendar,
		lastWorn:     input.LastWorn,
	}
}

func (h *WardrobeHandler) ShowWardrobe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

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

	user := auth.MustGetFromContext(ctx)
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

	stats := service.SummarizeWardrobe(append(slices.Clip(active), archived...))
	templ.Handler(pages.Wardrobe(pages.WardrobeView{
		Items: items, Uploads: uploads, Stats: stats, ShowArchived: filter.Archived, ArchivedCount: len(archived),
		Filter: filter, FilterValues: filterValues,
	})).ServeHTTP(w, r)
}

func wardrobeFilter(r *http.Request) service.ItemFilter {
	q := r.URL.Query()
	return service.ItemFilter{
		Query:    strings.TrimSpace(q.Get("q")),
		Category: strings.TrimSpace(q.Get("category")),
		Brand:    strings.TrimSpace(q.Get("brand")),
		Color:    strings.TrimSpace(q.Get("color")),
		Size:     strings.TrimSpace(q.Get("size")),
		Material: strings.TrimSpace(q.Get("material")),
		Archived: q.Get("archived") == "1",
		Due:      q.Get("due") == "1",
		Favourite: q.Get("fav") == "1",
		Season:    wardrobeSeason(q.Get("season")),
		DraftsOnly: q.Get("filter") == "drafts",
	}
}

func wardrobeSeason(value string) string {
	season, ok := service.ParseSeason(value)
	if !ok {
		return ""
	}
	return season
}

const homeDraftLimit = 8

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

	newest := slices.Clone(items)
	slices.SortStableFunc(newest, func(a, b service.Item) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	limit := min(len(newest), 6)
	recentItems := make([]components.ItemThumbData, 0, limit)
	for _, item := range newest[:limit] {
		recentItems = append(recentItems, components.ThumbFromItem(item))
	}

	today := todayUTC()
	view := pages.HomeView{Today: today, HasOutfits: len(outfits) > 0, Recently: recentItems}
	view.DraftItems = draftItems(newest, homeDraftLimit)
	view.DraftOutfits, err = h.outfitLister.ListDraftOutfits(ctx, homeDraftLimit)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list draft outfits", slog.Any("error", err))
	}
	view.DueWash = service.DueForWash(newest, service.HomeListLimit)
	view.LastWorn, err = h.lastWorn.ListLastWornDates(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list last worn dates", slog.Any("error", err))
	} else {
		view.NotWorn = service.NotWornSince(newest, view.LastWorn, today.AddDate(0, 0, -service.NotWornDays), service.HomeListLimit)
	}
	view.Day, err = h.calendar.GetDay(ctx, today)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get today's outfit", slog.Any("error", err))
	}
	if view.Day == nil && view.HasOutfits {
		days, err := h.calendar.ListRange(ctx, today.AddDate(0, 0, -recentOutfitDays), today)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list recent outfit days", slog.Any("error", err))
		}
		view.Recent = service.RecentOutfits(days, recentOutfitLimit)
	}

	templ.Handler(pages.Home(view)).ServeHTTP(w, r)
}
