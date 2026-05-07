package handlers

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type WardrobeService interface {
	ListItems(ctx context.Context) ([]service.Item, error)
}

type OutfitLister interface {
	ListOutfits(ctx context.Context) ([]service.Outfit, error)
}

type WardrobeHandler struct {
	logger        *slog.Logger
	service       WardrobeService
	outfitLister  OutfitLister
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

	items, err := h.service.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.Wardrobe(items)).ServeHTTP(w, r)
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
	limit := len(items)
	if limit > 6 {
		limit = 6
	}
	for i := len(items) - 1; i >= 0 && len(recentItems) < limit; i-- {
		it := items[i]
		recentItems = append(recentItems, components.ItemThumbData{
			ID:       it.ID.String(),
			Name:     it.Name,
			Category: it.Category,
			Brand:    it.Brand,
			ImageURL: it.ImageURL,
		})
	}

	templ.Handler(pages.Home(len(items), len(outfits), recentItems)).ServeHTTP(w, r)
}
