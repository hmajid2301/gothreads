package sse

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

type ItemService interface {
	ListRecentItemUploads(ctx context.Context, userID uuid.UUID, limit int32) ([]service.ItemUpload, error)
}

type ItemHandler struct {
	logger  *slog.Logger
	service ItemService
}

func NewItemHandler(logger *slog.Logger, service ItemService) *ItemHandler {
	return &ItemHandler{logger: logger, service: service}
}

func (h *ItemHandler) StreamUploadEvents(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	ctx := r.Context()
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	SetHeaders(w)

	previous, err := h.service.ListRecentItemUploads(ctx, userID, 20)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list initial item uploads", "error", err)
		return
	}
	previousByID := make(map[string]service.ItemUpload, len(previous))
	for _, upload := range previous {
		previousByID[upload.ID.String()] = upload
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current, err := h.service.ListRecentItemUploads(ctx, userID, 20)
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to poll item uploads", "error", err)
				return
			}

			if !haveUploadsChanged(previousByID, current) {
				continue
			}

			payload, err := renderUploadEventsHTML(ctx, previousByID, current)
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to render upload event", "error", err)
				return
			}
			if payload == "" {
				continue
			}

			if err := WriteMessage(w, payload); err != nil {
				h.logger.ErrorContext(ctx, "failed to write upload event", "error", err)
				return
			}
			flusher.Flush()

			previousByID = make(map[string]service.ItemUpload, len(current))
			for _, upload := range current {
				previousByID[upload.ID.String()] = upload
			}
		}
	}
}
