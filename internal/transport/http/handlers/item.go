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
	UploadAndAnalyze(ctx context.Context, userID uuid.UUID, imageData []byte) (service.UploadAndAnalyzeResult, error)
	UploadManual(ctx context.Context, userID uuid.UUID, input service.UploadManualInput) (service.Item, error)
	CreateItem(ctx context.Context, userID uuid.UUID, input service.CreateItemInput) (service.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
	ListItems(ctx context.Context) ([]service.Item, error)
	UpdateItem(ctx context.Context, itemID uuid.UUID, input service.UpdateItemInput) (service.Item, error)
	DeleteItem(ctx context.Context, itemID uuid.UUID) error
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

	var input service.CreateItemInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		h.logger.ErrorContext(ctx, "failed to decode request body", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	if err := h.validate.Struct(input); err != nil {
		if errs, ok := err.(validator.ValidationErrors); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	item, err := h.service.CreateItem(ctx, user.UserID, input)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to create item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create item")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(item); err != nil {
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
	if err := json.NewEncoder(w).Encode(items); err != nil {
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
	var input service.UpdateItemInput
	if strings.HasPrefix(contentType, "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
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

	if err := h.validate.Struct(input); err != nil {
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
	if err := json.NewEncoder(w).Encode(item); err != nil {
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

func (h *ItemHandler) UploadAndAnalyze(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	imageData, err := h.readImageFile(w, r)
	if err != nil {
		return
	}

	result, err := h.service.UploadAndAnalyze(ctx, user.UserID, imageData)
	if err != nil {
		h.logger.ErrorContext(ctx, "upload and analyze failed", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Upload failed")
		return
	}

	w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s/edit", result.Item.ID.String()))
	response.SuccessWithToast(w, r, fmt.Sprintf("%s added to wardrobe!", result.Item.Name))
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

func (h *ItemHandler) readImageFile(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if err := r.ParseMultipartForm(maxUploadMemory); err != nil {
		response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "File too large")
		return nil, err
	}

	file, _, err := r.FormFile("image")
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "No image provided")
		return nil, err
	}
	defer func() { _ = file.Close() }()

	imageBytes, err := io.ReadAll(io.LimitReader(file, maxImageSize+1))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to read file")
		return nil, err
	}

	if len(imageBytes) > maxImageSize {
		response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "File larger than 15MB")
		return nil, fmt.Errorf("file too large")
	}

	if len(imageBytes) < 512 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "File too small to validate")
		return nil, fmt.Errorf("file too small")
	}

	if err := validateImageType(imageBytes); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Only JPEG, PNG, WEBP allowed")
		return nil, err
	}

	if err := validateImageDimensions(imageBytes); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, err.Error())
		return nil, err
	}

	return imageBytes, nil
}
