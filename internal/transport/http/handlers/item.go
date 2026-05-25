package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/pages"
)

type ItemService interface {
	UploadAndAnalyzeMany(ctx context.Context, userID uuid.UUID, input service.UploadAndAnalyzeManyInput) (service.UploadAndAnalyzeManyResult, error)
	ListRecentItemUploads(ctx context.Context, userID uuid.UUID, limit int32) ([]service.ItemUpload, error)
	UploadManual(ctx context.Context, userID uuid.UUID, input service.UploadManualInput) (service.Item, error)
	CreateItem(ctx context.Context, userID uuid.UUID, input service.CreateItemInput) (service.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
	ListItems(ctx context.Context) ([]service.Item, error)
	UpdateItem(ctx context.Context, itemID uuid.UUID, input service.UpdateItemInput) (service.Item, error)
	DeleteItem(ctx context.Context, itemID uuid.UUID) error
}

type createItemRequest struct {
	Name        string `json:"name" validate:"required,min=1,max=255"`
	Description string `json:"description" validate:"max=1000"`
	Category    string `json:"category" validate:"required,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand       string `json:"brand" validate:"max=100"`
	Color       string `json:"color" validate:"max=50"`
	Size        string `json:"size" validate:"max=20"`
	ImageURL    string `json:"image_url" validate:"omitempty,url"`
}

type updateItemRequest struct {
	Name        string `json:"name" validate:"required,min=1,max=255"`
	Description string `json:"description" validate:"max=1000"`
	Category    string `json:"category" validate:"required,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand       string `json:"brand" validate:"max=100"`
	Color       string `json:"color" validate:"max=50"`
	Size        string `json:"size" validate:"max=20"`
	ImageURL    string `json:"image_url" validate:"omitempty,url"`
}

type itemResponse struct {
	ID          uuid.UUID `json:"id"`
	UserID      uuid.UUID `json:"user_id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Category    string    `json:"category"`
	Brand       string    `json:"brand,omitempty"`
	Color       string    `json:"color,omitempty"`
	Size        string    `json:"size,omitempty"`
	ImageURL    string    `json:"image_url,omitempty"`
}

type ItemHandler struct {
	logger   *slog.Logger
	service  ItemService
	validate *validator.Validate
}

func NewItemHandler(
	logger *slog.Logger,
	service ItemService,
) *ItemHandler {
	return &ItemHandler{
		logger:   logger,
		service:  service,
		validate: validator.New(),
	}
}

func (h *ItemHandler) ShowNewItem(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.NewItem()).ServeHTTP(w, r)
}

func (h *ItemHandler) CreateItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var reqBody createItemRequest
	if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
		h.logger.ErrorContext(ctx, "failed to decode request body", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	if err := h.validate.Struct(reqBody); err != nil {
		if errs, ok := err.(validator.ValidationErrors); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	item, err := h.service.CreateItem(ctx, user.UserID, service.CreateItemInput{
		Name:        reqBody.Name,
		Description: reqBody.Description,
		Category:    reqBody.Category,
		Brand:       reqBody.Brand,
		Color:       reqBody.Color,
		Size:        reqBody.Size,
		ImageURL:    reqBody.ImageURL,
	})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to create item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create item")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(toItemResponse(item)); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) GetItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
		return
	}

	w.Header().Set("Content-Type", "text/html")
	templ.Handler(pages.ItemDetail(item)).ServeHTTP(w, r)
}

func (h *ItemHandler) EditItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
		return
	}

	w.Header().Set("Content-Type", "text/html")
	templ.Handler(pages.EditItem(item, r.URL.Query().Get("source") == "ai")).ServeHTTP(w, r)
}

func (h *ItemHandler) ListItems(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	items, err := h.service.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to list items")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(toItemResponses(items)); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	contentType := r.Header.Get("Content-Type")
	var reqBody updateItemRequest
	var input service.UpdateItemInput
	validationTarget := any(input)
	if strings.HasPrefix(contentType, "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		validationTarget = reqBody
		input = service.UpdateItemInput{
			Name:        reqBody.Name,
			Description: reqBody.Description,
			Category:    reqBody.Category,
			Brand:       reqBody.Brand,
			Color:       reqBody.Color,
			Size:        reqBody.Size,
			ImageURL:    reqBody.ImageURL,
		}
	} else {
		if err := r.ParseForm(); err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid form data")
			return
		}
		input = service.UpdateItemInput{
			Name:        r.FormValue("name"),
			Description: r.FormValue("description"),
			Category:    r.FormValue("category"),
			Brand:       r.FormValue("brand"),
			Color:       r.FormValue("color"),
			Size:        r.FormValue("size"),
			ImageURL:    r.FormValue("image_url"),
		}
	}

	if err := h.validate.Struct(validationTarget); err != nil {
		if errs, ok := err.(validator.ValidationErrors); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	item, err := h.service.UpdateItem(ctx, itemID, input)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to update item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s", item.ID.String()))
		response.SuccessWithToast(w, r, "Item updated")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(toItemResponse(item)); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) DeleteItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	err = h.service.DeleteItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete item")
		return
	}

	w.Header().Set("HX-Redirect", "/wardrobe")
	response.SuccessWithToast(w, r, "Item deleted")
}

func (h *ItemHandler) UploadManual(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseMultipartForm(maxUploadMemory); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse multipart form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "File too large")
		return
	}

	name := r.FormValue("name")
	category := r.FormValue("category")
	if name == "" {
		_, fh, _ := r.FormFile("image")
		if fh != nil {
			name = strings.TrimSuffix(fh.Filename, filepath.Ext(fh.Filename))
		}
		if name == "" {
			name = "Untitled"
		}
	}
	if category == "" {
		category = "Tops"
	}

	var imageData []byte
	file, _, err := r.FormFile("image")
	if err == nil {
		defer func() { _ = file.Close() }()
		imageData, _ = io.ReadAll(io.LimitReader(file, maxImageSize+1))
	}

	if len(imageData) == 0 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Photo is required")
		return
	}

	item, err := h.service.UploadManual(ctx, user.UserID, service.UploadManualInput{
		Name:        name,
		Description: r.FormValue("description"),
		Category:    category,
		Brand:       r.FormValue("brand"),
		Color:       r.FormValue("color"),
		Size:        r.FormValue("size"),
		ImageData:   imageData,
	})
	if err != nil {
		h.logger.ErrorContext(ctx, "manual upload failed", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create item")
		return
	}

	w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s/edit", item.ID.String()))
	response.SuccessWithToast(w, r, fmt.Sprintf("%s added to wardrobe!", item.Name))
}

func toItemResponse(item service.Item) itemResponse {
	return itemResponse{
		ID:          item.ID,
		UserID:      item.UserID,
		Name:        item.Name,
		Description: item.Description,
		Category:    item.Category,
		Brand:       item.Brand,
		Color:       item.Color,
		Size:        item.Size,
		ImageURL:    item.ImageURL,
	}
}

func toItemResponses(items []service.Item) []itemResponse {
	result := make([]itemResponse, len(items))
	for i, item := range items {
		result[i] = toItemResponse(item)
	}
	return result
}
