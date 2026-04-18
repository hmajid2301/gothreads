package handlers

import (
	"context"
	"io"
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

type Storage interface {
	Upload(ctx context.Context, data []byte, filename string) (string, error)
}

type WardrobeHandler struct {
	logger  *slog.Logger
	service WardrobeService
	storage Storage
}

func NewWardrobeHandler(logger *slog.Logger, service WardrobeService, storage Storage) *WardrobeHandler {
	return &WardrobeHandler{
		logger:  logger,
		service: service,
		storage: storage,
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

func (h *WardrobeHandler) UploadItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse multipart form", slog.Any("error", err))
		http.Error(w, "File too large", http.StatusRequestEntityTooLarge)
		return
	}

	file, filename, err := r.FormFile("image")
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get file", slog.Any("error", err))
		http.Error(w, "No image provided", http.StatusBadRequest)
		return
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(file)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to read file", slog.Any("error", err))
		http.Error(w, "Failed to read file", http.StatusInternalServerError)
		return
	}

	url, err := h.storage.Upload(ctx, data, filename.Filename)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to upload to storage", slog.Any("error", err))
		http.Error(w, "Failed to upload", http.StatusInternalServerError)
		return
	}

	input := service.CreateItemInput{
		Name:     r.FormValue("name"),
		Category: r.FormValue("category"),
		Brand:    r.FormValue("brand"),
		Color:    r.FormValue("color"),
		Size:     r.FormValue("size"),
		ImageURL: url,
	}

	if input.Name == "" {
		input.Name = "Untitled Item"
	}
	if input.Category == "" {
		input.Category = "Tops"
	}

	_, err = h.service.CreateItem(ctx, user.UserID, input)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to create item", slog.Any("error", err))
		http.Error(w, "Failed to save item", http.StatusInternalServerError)
		return
	}

	h.logger.InfoContext(ctx, "item created", slog.String("name", input.Name), slog.String("image_url", url))

	http.Redirect(w, r, "/wardrobe", http.StatusSeeOther)
}
