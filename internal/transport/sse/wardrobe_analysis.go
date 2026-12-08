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

type WardrobeAnalysisService interface {
	LatestWardrobeAnalysis(ctx context.Context, userID uuid.UUID) (service.WardrobeAnalysisState, error)
}

type WardrobeAnalysisHandler struct {
	logger  *slog.Logger
	service WardrobeAnalysisService
	poll    time.Duration
}

func NewWardrobeAnalysisHandler(logger *slog.Logger, service WardrobeAnalysisService) *WardrobeAnalysisHandler {
	return &WardrobeAnalysisHandler{logger: logger, service: service, poll: 500 * time.Millisecond}
}

// StreamEvents waits for the running analysis to settle, sends the final card
// once and ends the stream; the swap removes the listening element.
func (h *WardrobeAnalysisHandler) StreamEvents(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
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
			state, err := h.service.LatestWardrobeAnalysis(ctx, userID)
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to poll wardrobe analysis", slog.Any("error", err))
				return
			}
			if state.Status == service.WardrobeAnalysisRunning {
				continue
			}

			payload, err := renderSSEComponent(ctx, pages.WardrobeAnalysis(state))
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to render wardrobe analysis", slog.Any("error", err))
				return
			}
			if err := WriteMessage(w, payload); err != nil {
				h.logger.ErrorContext(ctx, "failed to write wardrobe analysis sse message", slog.Any("error", err))
				return
			}
			flusher.Flush()
			return
		}
	}
}
