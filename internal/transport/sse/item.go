package sse

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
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

			if !uploadsChanged(previousByID, current) {
				continue
			}

			payload, err := h.renderUploadEventHTML(ctx, previousByID, current)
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

func (h *ItemHandler) renderUploadEventHTML(ctx context.Context, previousByID map[string]service.ItemUpload, current []service.ItemUpload) (string, error) {
	var buf bytes.Buffer
	if err := components.ItemUploadQueuePanelOOB(current).Render(ctx, &buf); err != nil {
		return "", fmt.Errorf("failed to render upload queue panel: %w", err)
	}

	for _, upload := range current {
		previous, ok := previousByID[upload.ID.String()]
		if !ok || previous.Status == upload.Status {
			continue
		}

		switch upload.Status {
		case service.ItemUploadStatusCompleted:
			if err := components.CompletedUploadItemOOB(upload).Render(ctx, &buf); err != nil {
				return "", fmt.Errorf("failed to render completed upload item: %w", err)
			}
			message := fmt.Sprintf("%s added to wardrobe", upload.SourceFilename)
			if upload.CreatedItem != nil && upload.CreatedItem.Name != "" {
				message = fmt.Sprintf("%s added to wardrobe", upload.CreatedItem.Name)
			}
			if err := components.Toast(message, components.ToastSuccess).Render(ctx, &buf); err != nil {
				return "", fmt.Errorf("failed to render completed upload toast: %w", err)
			}
		case service.ItemUploadStatusFailed:
			if err := components.Toast(fmt.Sprintf("%s failed", upload.SourceFilename), components.ToastWarning).Render(ctx, &buf); err != nil {
				return "", fmt.Errorf("failed to render failed upload toast: %w", err)
			}
		}
	}

	return buf.String(), nil
}

func uploadsChanged(previousByID map[string]service.ItemUpload, current []service.ItemUpload) bool {
	if len(previousByID) != len(current) {
		return true
	}

	for _, upload := range current {
		previous, ok := previousByID[upload.ID.String()]
		if !ok {
			return true
		}
		if previous.Status != upload.Status || !previous.UpdatedAt.Equal(upload.UpdatedAt) || previous.ErrorMessage != upload.ErrorMessage {
			return true
		}
	}

	return false
}
