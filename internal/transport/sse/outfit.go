package sse

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

type OutfitService interface {
	ListRecentOutfitAIEvents(ctx context.Context, userID uuid.UUID, limit int32) ([]service.OutfitAIEvent, error)
}

type OutfitHandler struct {
	logger  *slog.Logger
	service OutfitService
}

func NewOutfitHandler(logger *slog.Logger, service OutfitService) *OutfitHandler {
	return &OutfitHandler{logger: logger, service: service}
}

func (h *OutfitHandler) StreamAIEvents(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	ctx := r.Context()
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	SetHeaders(w)

	connectedAt := time.Now()
	var previous map[string]service.OutfitAIEvent
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current, err := h.service.ListRecentOutfitAIEvents(ctx, userID, 10)
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to poll outfit ai events", "error", err)
				return
			}

			if previous == nil {
				previous = baselineEvents(current, connectedAt)
			}

			changed := diffEvents(previous, current)
			if len(changed) == 0 {
				continue
			}

			for _, event := range changed {
				if r.URL.Query().Get("mode") == "suggest" && (event.Type == service.OutfitAIEventRateApplied || event.Type == service.OutfitAIEventRateFailed) {
					continue
				}
				payload, err := renderOutfitAIEvent(ctx, event)
				if err != nil {
					h.logger.ErrorContext(ctx, "failed to render outfit ai event", "error", err)
					return
				}
				if payload == "" {
					continue
				}
				if err := WriteMessage(w, payload); err != nil {
					h.logger.ErrorContext(ctx, "failed to write outfit ai sse message", "error", err)
					return
				}
				flusher.Flush()
			}

			previous = make(map[string]service.OutfitAIEvent, len(current))
			for _, event := range current {
				previous[event.ID.String()] = event
			}
		}
	}
}
