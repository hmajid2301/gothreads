package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

type BuilderImporter interface {
	QueueImports(ctx context.Context, userID uuid.UUID, input service.QueueImportsInput) ([]service.ItemUpload, error)
}

type BuilderUploader interface {
	UploadAndAnalyzeMany(ctx context.Context, userID uuid.UUID, input service.UploadAndAnalyzeManyInput) (service.UploadAndAnalyzeManyResult, error)
	GetItemUpload(ctx context.Context, userID, jobID uuid.UUID) (service.ItemUpload, error)
}

type BuilderItemSources struct {
	Imports BuilderImporter
	Uploads BuilderUploader
}

func (h *OutfitHandler) WithItemSources(sources BuilderItemSources) *OutfitHandler {
	h.sources = sources
	return h
}

type addItemLinkRequest struct {
	URL string `json:"url" validate:"required,http_url,max=2048"`
}

func formCategoryHint(w http.ResponseWriter, r *http.Request) (string, bool) {
	category := strings.TrimSpace(r.FormValue("category"))
	if category != "" && !slices.Contains(service.ItemCategories, category) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Unknown category")
		return "", false
	}
	return category, true
}

func (h *OutfitHandler) AddItemFromLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	outfitID, ok := pathOutfitID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	req := addItemLinkRequest{URL: strings.TrimSpace(r.FormValue("url"))}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Paste a shop link first")
		return
	}
	category, ok := formCategoryHint(w, r)
	if !ok {
		return
	}

	uploads, err := h.sources.Imports.QueueImports(ctx, user.UserID, service.QueueImportsInput{Links: []string{req.URL}, OutfitID: &outfitID, CategoryHint: category})
	if err != nil || len(uploads) == 0 {
		h.addItemError(w, r, err)
		return
	}
	h.renderPendingItem(w, r, outfitID, uploads[0])
}

func (h *OutfitHandler) AddItemFromPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	outfitID, ok := pathOutfitID(w, r)
	if !ok {
		return
	}
	files, err := readImageFiles(w, r)
	if err != nil {
		return
	}
	if len(files) != 1 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose one photo")
		return
	}
	category, ok := formCategoryHint(w, r)
	if !ok {
		return
	}

	result, err := h.sources.Uploads.UploadAndAnalyzeMany(ctx, user.UserID, service.UploadAndAnalyzeManyInput{Files: files, OutfitID: &outfitID, CategoryHint: category})
	if err != nil || len(result.Uploads) == 0 {
		h.addItemError(w, r, err)
		return
	}
	h.renderPendingItem(w, r, outfitID, result.Uploads[0])
}

func (h *OutfitHandler) ShowPendingItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	outfitID, ok := pathOutfitID(w, r)
	if !ok {
		return
	}
	jobID, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid upload ID")
		return
	}

	upload, err := h.sources.Uploads.GetItemUpload(ctx, user.UserID, jobID)
	if err != nil {
		if errors.Is(err, service.ErrNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Upload not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get pending builder item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load upload")
		return
	}
	if upload.OutfitID == nil || *upload.OutfitID != outfitID {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Upload not found")
		return
	}
	templ.Handler(components.BuilderPendingItem(outfitID.String(), upload)).ServeHTTP(w, r)
}

func (h *OutfitHandler) renderPendingItem(w http.ResponseWriter, r *http.Request, outfitID uuid.UUID, upload service.ItemUpload) {
	templ.Handler(templ.Join(
		components.BuilderPendingItem(outfitID.String(), upload),
		components.UploadQueuedSignal(),
	)).ServeHTTP(w, r)
}

func (h *OutfitHandler) addItemError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrOutfitNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
	default:
		h.logger.ErrorContext(r.Context(), "failed to add item from builder", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't add that item. Try again later.")
	}
}
