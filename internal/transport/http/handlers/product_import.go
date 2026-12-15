package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

const maxPastedPageBytes = 2 << 20

type ProductImportService interface {
	QueueImports(ctx context.Context, userID uuid.UUID, input service.QueueImportsInput) ([]service.ItemUpload, error)
	RetryImport(ctx context.Context, userID uuid.UUID, input service.RetryImportInput) (service.ItemUpload, error)
	ListMaterialSuggestions(ctx context.Context) ([]string, error)
}

type ProductImportHandler struct {
	logger  *slog.Logger
	service ProductImportService
}

func NewProductImportHandler(logger *slog.Logger, service ProductImportService) *ProductImportHandler {
	return &ProductImportHandler{logger: logger, service: service}
}

func (h *ProductImportHandler) ShowFromLink(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.FromLink(materialSuggestions(r.Context(), h.logger, h.service))).ServeHTTP(w, r)
}

func (h *ProductImportHandler) Batch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	uploads, err := h.service.QueueImports(ctx, user.UserID, service.QueueImportsInput{Links: strings.Fields(r.FormValue("urls"))})
	switch {
	case errors.Is(err, service.ErrNoLinks):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Add a shop link first")
		return
	case errors.Is(err, service.ErrTooManyLinks):
		response.ErrorWithToast(w, r, http.StatusBadRequest, fmt.Sprintf("Add up to %d links at a time", service.MaxImportLinks))
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to queue link imports", "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't start those imports. Try again later.")
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = components.ItemUploadQueuePanelOOB(uploads).Render(ctx, w)
	_ = pages.FromLinkQueued(len(uploads), true).Render(ctx, w)
	_ = components.Toast("Importing in the background", components.ToastSuccess).Render(ctx, w)
}

func (h *ProductImportHandler) Retry(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	jobID, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid import ID")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPastedPageBytes)
	if err := r.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "That page source is too large")
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	upload, err := h.service.RetryImport(ctx, user.UserID, service.RetryImportInput{JobID: jobID, PageHTML: r.FormValue("page_html")})
	switch {
	case errors.Is(err, service.ErrImportNotRetryable):
		response.ErrorWithToast(w, r, http.StatusConflict, "That import can't be retried")
		return
	case errors.Is(err, service.ErrNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Import not found")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to retry link import", "job_id", jobID, "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't retry that import. Try again later.")
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = components.ItemUploadQueuePanelOOB([]service.ItemUpload{upload}).Render(ctx, w)
}
