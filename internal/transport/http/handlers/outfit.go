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
	"slices"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type OutfitService interface {
	CreateOutfit(ctx context.Context, userID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	ListOutfits(ctx context.Context) ([]service.Outfit, error)
	ListOutfitsByOccasion(ctx context.Context, occasion string) ([]service.Outfit, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
	DeleteOutfit(ctx context.Context, outfitID uuid.UUID) error
	UpdateOutfit(ctx context.Context, outfitID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	ListItemsForBuilder(ctx context.Context) ([]service.Item, error)

	EnqueueSuggestOutfit(ctx context.Context, userID uuid.UUID, occasion string) (uuid.UUID, error)
	EnqueueRateOutfit(ctx context.Context, userID uuid.UUID, itemIDs []uuid.UUID) (uuid.UUID, error)
	CreateOutfitPhoto(ctx context.Context, userID, outfitID uuid.UUID, imageData []byte) (service.OutfitPhoto, error)
	ListOutfitPhotos(ctx context.Context, outfitID uuid.UUID) ([]service.OutfitPhoto, error)
	DeleteOutfitPhoto(ctx context.Context, outfitID, photoID uuid.UUID) error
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

	occasion := r.URL.Query().Get("occasion")
	if !slices.Contains(service.Occasions, occasion) {
		occasion = ""
	}

	outfits, err := h.service.ListOutfitsByOccasion(ctx, occasion)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.Outfits(outfits, occasion)).ServeHTTP(w, r)
}

func (h *OutfitHandler) ShowOutfitBuilder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	items, err := h.service.ListItemsForBuilder(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for builder", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.OutfitBuilder(items, nil)).ServeHTTP(w, r)
}

func (h *OutfitHandler) ShowEditOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitID, err := uuid.FromString(r.PathValue("id"))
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
		h.logger.ErrorContext(ctx, "failed to get outfit for edit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get outfit")
		return
	}

	items, err := h.service.ListItemsForBuilder(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for builder", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load wardrobe")
		return
	}

	templ.Handler(pages.OutfitBuilder(items, &outfit)).ServeHTTP(w, r)
}

type createOutfitRequest struct {
	Name        string   `json:"name" validate:"required,max=255"`
	Description string   `json:"description" validate:"max=1000"`
	Occasion    string   `json:"occasion" validate:"omitempty,oneof='Casual' 'Business Casual' 'Date Night' 'Formal' 'Athletic' 'Weekend' 'Travel'"`
	ItemIDs     []string `json:"item_ids" validate:"required,min=1,dive,required,uuid"`
}

type rawCreateOutfitRequest struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Occasion    string          `json:"occasion"`
	ItemIDs     json.RawMessage `json:"item_ids"`
}

func (h *OutfitHandler) decodeOutfitRequest(w http.ResponseWriter, r *http.Request) (service.CreateOutfitInput, bool) {
	ctx := r.Context()

	var raw rawCreateOutfitRequest
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		h.logger.ErrorContext(ctx, "failed to decode outfit request", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return service.CreateOutfitInput{}, false
	}

	itemIDStrs, err := decodeItemIDs(raw.ItemIDs)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return service.CreateOutfitInput{}, false
	}

	req := createOutfitRequest{Name: strings.TrimSpace(raw.Name), Description: raw.Description, Occasion: raw.Occasion, ItemIDs: itemIDStrs}
	if err := h.validate.Struct(req); err != nil {
		var validationErrs validator.ValidationErrors
		if errors.As(err, &validationErrs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(validationErrs))
			return service.CreateOutfitInput{}, false
		}
		h.logger.ErrorContext(ctx, "failed to validate outfit request", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return service.CreateOutfitInput{}, false
	}

	itemIDs := make([]uuid.UUID, 0, len(req.ItemIDs))
	for _, idStr := range req.ItemIDs {
		itemIDs = append(itemIDs, uuid.FromStringOrNil(idStr))
	}

	return service.CreateOutfitInput{Name: req.Name, Description: req.Description, Occasion: req.Occasion, ItemIDs: itemIDs}, true
}

func (h *OutfitHandler) CreateOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	input, ok := h.decodeOutfitRequest(w, r)
	if !ok {
		return
	}

	outfit, err := h.service.CreateOutfit(ctx, user.UserID, input)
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

func (h *OutfitHandler) UpdateOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	input, ok := h.decodeOutfitRequest(w, r)
	if !ok {
		return
	}

	outfit, err := h.service.UpdateOutfit(ctx, outfitID, input)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidOutfit):
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit data")
		case errors.Is(err, service.ErrOutfitNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		default:
			h.logger.ErrorContext(ctx, "failed to update outfit", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update outfit")
		}
		return
	}

	w.Header().Set("HX-Redirect", fmt.Sprintf("/outfits/%s", outfit.ID.String()))
	response.SuccessWithToast(w, r, fmt.Sprintf("%s outfit updated!", outfit.Name))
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

func (h *OutfitHandler) UploadPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	imageData, ok := readImageUpload(h.logger, w, r)
	if !ok {
		return
	}

	if _, err := h.service.CreateOutfitPhoto(ctx, user.UserID, outfitID, imageData); err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to upload outfit photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to upload photo")
		return
	}

	h.renderOutfitPhotos(ctx, w, r, outfitID, "Photo uploaded")
}

func (h *OutfitHandler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}
	photoID, err := uuid.FromString(r.PathValue("photoID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo ID")
		return
	}

	if err := h.service.DeleteOutfitPhoto(ctx, outfitID, photoID); err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete outfit photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete photo")
		return
	}

	h.renderOutfitPhotos(ctx, w, r, outfitID, "Photo removed")
}

func (h *OutfitHandler) renderOutfitPhotos(ctx context.Context, w http.ResponseWriter, r *http.Request, outfitID uuid.UUID, toast string) {
	outfit, err := h.service.GetOutfit(ctx, outfitID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload outfit photos", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload outfit")
		return
	}
	templ.Handler(templ.Join(pages.OutfitPhotos(outfit), components.Toast(toast, components.ToastSuccess))).ServeHTTP(w, r)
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
			return req, fmt.Errorf("failed to decode json body: %w", err)
		}
		if req.ItemIDs, err = decodeItemIDs(rawReq.ItemIDs); err != nil {
			return req, err
		}
	case strings.HasPrefix(contentType, "multipart/form-data"):
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := parseMultipartForm(r); err != nil {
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

func decodeItemIDs(raw json.RawMessage) ([]string, error) {
	var ids []string
	switch trimmed := bytes.TrimSpace(raw); {
	case len(trimmed) == 0, bytes.Equal(trimmed, []byte("null")):
	case trimmed[0] == '[':
		if err := json.Unmarshal(trimmed, &ids); err != nil {
			return nil, fmt.Errorf("failed to decode json item_ids array: %w", err)
		}
	case trimmed[0] == '"':
		var id string
		if err := json.Unmarshal(trimmed, &id); err != nil {
			return nil, fmt.Errorf("failed to decode json item_ids string: %w", err)
		}
		ids = []string{id}
	default:
		return nil, errors.New("failed to decode json item_ids: unexpected type")
	}

	filtered := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" {
			filtered = append(filtered, id)
		}
	}
	return filtered, nil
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
