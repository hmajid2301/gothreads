package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"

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
}

type WardrobeHandler struct {
	logger       *slog.Logger
	service      WardrobeService
	outfitLister OutfitLister
}

func NewWardrobeHandler(logger *slog.Logger, service WardrobeService, outfitLister OutfitLister) *WardrobeHandler {
	return &WardrobeHandler{
		logger:       logger,
		service:      service,
		outfitLister: outfitLister,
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
	}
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

	recentItems := make([]components.ItemThumbData, 0, len(items))
	limit := min(len(items), 6)
	for i := len(items) - 1; i >= 0 && len(recentItems) < limit; i-- {
		thumb := components.ThumbFromItem(items[i])
		thumb.QuickWear = true
		recentItems = append(recentItems, thumb)
	}

	templ.Handler(pages.Home(len(items), len(outfits), recentItems)).ServeHTTP(w, r)
}
