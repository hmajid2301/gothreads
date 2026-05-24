package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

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
	RateOutfit(ctx context.Context, itemIDs []uuid.UUID) (ai.OutfitRating, error)

	EnqueueSuggestOutfit(ctx context.Context, userID uuid.UUID, occasion string) (uuid.UUID, error)
	EnqueueRateOutfit(ctx context.Context, userID uuid.UUID, itemIDs []uuid.UUID) (uuid.UUID, error)
	ListRecentJobsByKind(ctx context.Context, userID uuid.UUID, kind string, limit int32) ([]service.JobListRow, error)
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
	case []any:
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
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	occasion := r.FormValue("occasion")
	if occasion == "" {
		occasion = "Casual"
	}

	if _, err := h.service.EnqueueSuggestOutfit(ctx, user.UserID, occasion); err != nil {
		h.logger.ErrorContext(ctx, "failed to enqueue suggest outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start AI suggestion")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

type rateOutfitRequest struct {
	ItemIDs []string `json:"item_ids" validate:"required,min=1,dive,required,uuid"`
}

type rawRateOutfitRequest struct {
	ItemIDs json.RawMessage `json:"item_ids"`
}

func parseItemIDsRequest(r *http.Request) (rateOutfitRequest, error) {
	var req rateOutfitRequest

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return req, fmt.Errorf("read request body: %w", err)
	}

	contentType := r.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(contentType, "application/json") || (contentType == "" && len(bytes.TrimSpace(body)) > 0 && bytes.TrimSpace(body)[0] == '{'):
		var rawReq rawRateOutfitRequest
		if err := json.Unmarshal(body, &rawReq); err != nil {
			return req, fmt.Errorf("decode json body: %w", err)
		}

		switch trimmed := bytes.TrimSpace(rawReq.ItemIDs); {
		case len(trimmed) == 0, bytes.Equal(trimmed, []byte("null")):
			req.ItemIDs = []string{}
		case trimmed[0] == '[':
			if err := json.Unmarshal(trimmed, &req.ItemIDs); err != nil {
				return req, fmt.Errorf("decode json item_ids array: %w", err)
			}
		case trimmed[0] == '"':
			var itemID string
			if err := json.Unmarshal(trimmed, &itemID); err != nil {
				return req, fmt.Errorf("decode json item_ids string: %w", err)
			}
			req.ItemIDs = []string{itemID}
		default:
			return req, fmt.Errorf("decode json item_ids: unexpected type")
		}
	case strings.HasPrefix(contentType, "multipart/form-data"):
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return req, fmt.Errorf("parse multipart form: %w", err)
		}
		req.ItemIDs = r.Form["item_ids"]
	default:
		values, err := url.ParseQuery(string(body))
		if err != nil {
			return req, fmt.Errorf("parse form body: %w", err)
		}
		req.ItemIDs = values["item_ids"]
	}

	filtered := req.ItemIDs[:0]
	for _, itemID := range req.ItemIDs {
		if itemID == "" {
			continue
		}
		filtered = append(filtered, itemID)
	}
	if filtered == nil {
		filtered = []string{}
	}
	req.ItemIDs = filtered

	return req, nil
}

func (h *OutfitHandler) RateOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	req, err := parseItemIDsRequest(r)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to parse rate outfit request", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	if err := h.validate.Struct(req); err != nil {
		var validationErrs validator.ValidationErrors
		if errors.As(err, &validationErrs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(validationErrs))
			return
		}

		h.logger.ErrorContext(ctx, "failed to validate rate outfit request", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	itemIDs := make([]uuid.UUID, 0, len(req.ItemIDs))
	for _, idStr := range req.ItemIDs {
		id, err := uuid.FromString(idStr)
		if err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		itemIDs = append(itemIDs, id)
	}

	if _, err := h.service.EnqueueRateOutfit(ctx, user.UserID, itemIDs); err != nil {
		h.logger.ErrorContext(ctx, "failed to enqueue rate outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start AI rating")
		return
	}

	w.WriteHeader(http.StatusNoContent)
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
