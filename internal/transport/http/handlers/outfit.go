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
	"gothreads/internal/service/ai"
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
	SuggestOutfit(ctx context.Context, occasion string) (ai.OutfitSuggestion, error)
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
	Name        string `json:"name" validate:"required,min=1,max=255"`
	Description string `json:"description" validate:"max=1000"`
	ItemIDs     any    `json:"item_ids" validate:"required"`
}

func (h *OutfitHandler) CreateOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req createOutfitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		// Try parsing as form
		if err := r.ParseForm(); err == nil {
			req.Name = r.FormValue("name")
			req.Description = r.FormValue("description")
			req.ItemIDs = r.Form["item_ids"]
		} else {
			h.logger.ErrorContext(ctx, "failed to decode request body", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
	}

	// Convert item_ids to []string
	var itemIDStrs []string
	switch v := req.ItemIDs.(type) {
	case []interface{}:
		for _, i := range v {
			if s, ok := i.(string); ok && s != "" {
				itemIDStrs = append(itemIDStrs, s)
			}
		}
	case []string:
		for _, s := range v {
			if s != "" {
				itemIDStrs = append(itemIDStrs, s)
			}
		}
	case string:
		if v != "" {
			itemIDStrs = []string{v}
		}
	}

	if len(itemIDStrs) == 0 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "At least one item is required")
		return
	}

	itemIDs := make([]uuid.UUID, len(itemIDStrs))
	for i, idStr := range itemIDStrs {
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

func (h *OutfitHandler) SuggestOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	occasion := r.FormValue("occasion")
	if occasion == "" {
		occasion = "Casual"
	}

	suggestion, err := h.service.SuggestOutfit(ctx, occasion)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to suggest outfit", slog.Any("error", err))
		templ.Handler(pages.AISuggestionError("AI suggestion unavailable. Please try again.")).ServeHTTP(w, r)
		return
	}

	if len(suggestion.Items) == 0 {
		templ.Handler(pages.AISuggestionError("No suggestions found. Try adding more items to your wardrobe.")).ServeHTTP(w, r)
		return
	}

	// Get items from DB to get actual images
	items, err := h.service.ListItemsForBuilder(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	// Build item ID map
	itemMap := make(map[string]db.Item)
	for _, item := range items {
		itemMap[item.ID.String()] = item
	}

	// Get selected items in order from suggestion
	var selectedItems []db.Item
	reasons := make(map[string]string)
	for _, si := range suggestion.Items {
		if item, ok := itemMap[si.ID]; ok {
			selectedItems = append(selectedItems, item)
			reasons[si.ID] = si.Reason
		}
	}

	// Return selected items section directly
	templ.Handler(pages.SelectedItemsSection(selectedItems, suggestion.Name, suggestion.Description, reasons)).ServeHTTP(w, r)
}

func (h *OutfitHandler) ToggleItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.URL.Query().Get("id")
	if itemIDStr == "" {
		http.Error(w, "Missing item ID", http.StatusBadRequest)
		return
	}

	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		http.Error(w, "Invalid item ID", http.StatusBadRequest)
		return
	}

	items, err := h.service.ListItemsForBuilder(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	var selected db.Item
	for _, item := range items {
		if item.ID == itemID {
			selected = item
			break
		}
	}

	if selected.ID == uuid.Nil {
		http.Error(w, "Item not found", http.StatusNotFound)
		return
	}

	templ.Handler(pages.SelectedItemCard(selected)).ServeHTTP(w, r)
}
