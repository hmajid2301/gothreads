package handlers

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/pages"
)

type WardrobeService interface {
	ListItems(ctx context.Context, userID uuid.UUID) ([]service.Item, error)
	CreateItem(ctx context.Context, userID uuid.UUID, input service.CreateItemInput) (service.Item, error)
}

type WardrobeHandler struct {
	logger  *slog.Logger
	service WardrobeService
}

func NewWardrobeHandler(logger *slog.Logger, service WardrobeService) *WardrobeHandler {
	return &WardrobeHandler{
		logger:  logger,
		service: service,
	}
}

func (h *WardrobeHandler) ShowWardrobe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	user := auth.MustGetFromContext(ctx)

	items, err := h.service.ListItems(ctx, user.UserID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.Wardrobe(items)).ServeHTTP(w, r)
}

func (h *WardrobeHandler) ShowHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	items, err := h.service.ListItems(ctx, user.UserID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.Home(len(items))).ServeHTTP(w, r)
}
