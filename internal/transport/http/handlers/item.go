package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/pages"
)

type ItemService interface {
	CreateItem(ctx context.Context, userID uuid.UUID, input service.CreateItemInput) (service.Item, error)
	GetItem(ctx context.Context, itemID, userID uuid.UUID) (service.Item, error)
	ListItems(ctx context.Context, userID uuid.UUID) ([]service.Item, error)
	UpdateItem(ctx context.Context, itemID, userID uuid.UUID, input service.UpdateItemInput) (service.Item, error)
	DeleteItem(ctx context.Context, itemID, userID uuid.UUID) error
}

type ItemHandler struct {
	logger   *slog.Logger
	service  ItemService
	validate *validator.Validate
}

func NewItemHandler(logger *slog.Logger, service ItemService) *ItemHandler {
	return &ItemHandler{
		logger:   logger,
		service:  service,
		validate: validator.New(),
	}
}

func (h *ItemHandler) CreateItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var input service.CreateItemInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		h.logger.ErrorContext(ctx, "failed to decode request body", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	if err := h.validate.Struct(input); err != nil {
		h.logger.ErrorContext(ctx, "validation failed", slog.Any("error", err))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	item, err := h.service.CreateItem(ctx, user.UserID, input)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to create item", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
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
	user := auth.MustGetFromContext(ctx)

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		http.Error(w, "Invalid item ID", http.StatusBadRequest)
		return
	}

	item, err := h.service.GetItem(ctx, itemID, user.UserID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			http.Error(w, "Item not found", http.StatusNotFound)
			return
		}
		h.logger.ErrorContext(ctx, "failed to get item", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		templ.Handler(pages.ItemDetail(item)).ServeHTTP(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(item); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) ListItems(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	items, err := h.service.ListItems(ctx, user.UserID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(items); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		http.Error(w, "Invalid item ID", http.StatusBadRequest)
		return
	}

	var input service.UpdateItemInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		h.logger.ErrorContext(ctx, "failed to decode request body", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	if err := h.validate.Struct(input); err != nil {
		h.logger.ErrorContext(ctx, "validation failed", slog.Any("error", err))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	item, err := h.service.UpdateItem(ctx, itemID, user.UserID, input)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			http.Error(w, "Item not found", http.StatusNotFound)
			return
		}
		h.logger.ErrorContext(ctx, "failed to update item", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(item); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) DeleteItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		http.Error(w, "Invalid item ID", http.StatusBadRequest)
		return
	}

	err = h.service.DeleteItem(ctx, itemID, user.UserID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			http.Error(w, "Item not found", http.StatusNotFound)
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete item", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *ItemHandler) ShowNewItem(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.NewItem()).ServeHTTP(w, r)
}

func (h *ItemHandler) CreateOrUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			h.logger.ErrorContext(ctx, "failed to parse multipart form", slog.Any("error", err))
			http.Error(w, "File too large", http.StatusRequestEntityTooLarge)
			return
		}

		file, _, err := r.FormFile("image")
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to get file", slog.Any("error", err))
			http.Error(w, "No image provided", http.StatusBadRequest)
			return
		}
		defer func() { _ = file.Close() }()

		templ.Handler(pages.NewItemUploaded("test-image.jpg")).ServeHTTP(w, r)
		return
	}

	var input service.CreateItemInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		h.logger.ErrorContext(ctx, "failed to decode request body", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	if err := h.validate.Struct(input); err != nil {
		h.logger.ErrorContext(ctx, "validation failed", slog.Any("error", err))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	item, err := h.service.CreateItem(ctx, user.UserID, input)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to create item", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(item); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}
