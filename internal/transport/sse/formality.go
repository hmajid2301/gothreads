package sse

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

type FormalityBackfillService interface {
	Latest(ctx context.Context, userID uuid.UUID) (service.FormalityBackfillState, error)
	Review(ctx context.Context, userID uuid.UUID) (service.FormalityReview, error)
}

type FormalityBackfillHandler struct {
	logger  *slog.Logger
	service FormalityBackfillService
	poll    time.Duration
}

func NewFormalityBackfillHandler(logger *slog.Logger, service FormalityBackfillService) *FormalityBackfillHandler {
	return &FormalityBackfillHandler{logger: logger, service: service, poll: 500 * time.Millisecond}
}

func (h *FormalityBackfillHandler) StreamEvents(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	ctx := r.Context()
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	SetHeaders(w)
	flusher.Flush()

	ticker := time.NewTicker(h.poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			state, err := h.service.Latest(ctx, userID)
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to poll formality suggestions", slog.Any("error", err))
				return
			}
			if state.Status == service.FormalityBackfillRunning {
				continue
			}

			review, err := h.service.Review(ctx, userID)
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to load formality review", slog.Any("error", err))
				return
			}
			payload, err := renderSSEComponent(ctx, pages.FormalityReviewState(review))
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to render formality review", slog.Any("error", err))
				return
			}
			if err := WriteMessage(w, payload); err != nil {
				h.logger.ErrorContext(ctx, "failed to write formality review sse message", slog.Any("error", err))
				return
			}
			flusher.Flush()
			return
		}
	}
}
