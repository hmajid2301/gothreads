package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/pages"
)

type OutfitService interface {
	CreateOutfit(ctx context.Context, userID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	ListOutfits(ctx context.Context) ([]service.Outfit, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
	DeleteOutfit(ctx context.Context, outfitID uuid.UUID) error
	ListItemsForBuilder(ctx context.Context) ([]db.Item, error)
}

type OutfitHandler struct {
	logger   *slog.Logger
	service  OutfitService
	validate *validator.Validate
}

func NewOutfitHandler(logger *slog.Logger, service OutfitService) *OutfitHandler {
	return &OutfitHandler{
		logger:   logger,
		service:  service,
		validate: validator.New(),
	}
}

func (h *OutfitHandler) ShowOutfits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfits, err := h.service.ListOutfits(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.Outfits(outfits)).ServeHTTP(w, r)
}

func (h *OutfitHandler) ShowOutfitBuilder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	items, err := h.service.ListItemsForBuilder(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for builder", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.OutfitBuilder(items)).ServeHTTP(w, r)
}

type createOutfitRequest struct {
	Name        string   `json:"name" validate:"required,min=1,max=255"`
	Description string   `json:"description" validate:"max=1000"`
	ItemIDs     []string `json:"item_ids" validate:"required,min=1,dive,required"`
}

func (h *OutfitHandler) CreateOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req createOutfitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.logger.ErrorContext(ctx, "failed to decode request body", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	if err := h.validate.Struct(req); err != nil {
		if errs, ok := err.(validator.ValidationErrors); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	itemIDs := make([]uuid.UUID, len(req.ItemIDs))
	for i, idStr := range req.ItemIDs {
		id, err := uuid.FromString(idStr)
		if err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, fmt.Sprintf("Invalid item ID: %s", idStr))
			return
		}
		itemIDs[i] = id
	}

	outfit, err := h.service.CreateOutfit(ctx, user.UserID, service.CreateOutfitInput{
		Name:        req.Name,
		Description: req.Description,
		ItemIDs:     itemIDs,
	})
	if err != nil {
		if errors.Is(err, service.ErrInvalidOutfit) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit data")
			return
		}
		h.logger.ErrorContext(ctx, "failed to create outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create outfit")
		return
	}

	w.Header().Set("HX-Redirect", fmt.Sprintf("/outfits/%s", outfit.ID.String()))
	response.SuccessWithToast(w, r, fmt.Sprintf("%s outfit created!", outfit.Name))
}

func (h *OutfitHandler) GetOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitIDStr := r.PathValue("id")
	outfitID, err := uuid.FromString(outfitIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	outfit, err := h.service.GetOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get outfit")
		return
	}

	w.Header().Set("Content-Type", "text/html")
	templ.Handler(pages.OutfitDetail(outfit)).ServeHTTP(w, r)
}

func (h *OutfitHandler) DeleteOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitIDStr := r.PathValue("id")
	outfitID, err := uuid.FromString(outfitIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	err = h.service.DeleteOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete outfit")
		return
	}

	w.Header().Set("HX-Redirect", "/outfits")
	response.SuccessWithToast(w, r, "Outfit deleted")
}
