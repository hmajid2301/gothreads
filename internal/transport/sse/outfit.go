package sse

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/views/pages"
)

type OutfitService interface {
	ListRecentJobsByKind(ctx context.Context, userID uuid.UUID, kind string, limit int32) ([]service.JobListRow, error)
	ListItemsForBuilder(ctx context.Context) ([]db.Item, error)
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

	previous := make(map[string]service.JobListRow)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current, err := h.listRecentOutfitAIJobs(ctx, userID)
			if err != nil {
				h.logger.ErrorContext(ctx, "failed to poll outfit ai jobs", "error", err)
				return
			}

			changed := diffJobs(previous, current)
			if len(changed) == 0 {
				continue
			}

			for _, job := range changed {
				payload, err := h.renderOutfitAIJobEvent(ctx, job)
				if err != nil {
					h.logger.ErrorContext(ctx, "failed to render outfit ai job event", "error", err)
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

			previous = make(map[string]service.JobListRow, len(current))
			for _, j := range current {
				previous[j.ID.String()] = j
			}
		}
	}
}

func (h *OutfitHandler) listRecentOutfitAIJobs(ctx context.Context, userID uuid.UUID) ([]service.JobListRow, error) {
	suggest, err := h.service.ListRecentJobsByKind(ctx, userID, service.OutfitSuggestJobKind, 10)
	if err != nil {
		return nil, err
	}
	rate, err := h.service.ListRecentJobsByKind(ctx, userID, service.OutfitRateJobKind, 10)
	if err != nil {
		return nil, err
	}

	out := make([]service.JobListRow, 0, len(suggest)+len(rate))
	out = append(out, suggest...)
	out = append(out, rate...)
	return out, nil
}

func diffJobs(previous map[string]service.JobListRow, current []service.JobListRow) []service.JobListRow {
	var changed []service.JobListRow
	for _, j := range current {
		prev, ok := previous[j.ID.String()]
		if !ok {
			if j.Status == string(db.JobStatusCompleted) || j.Status == string(db.JobStatusFailed) {
				changed = append(changed, j)
			}
			continue
		}
		if prev.Status != j.Status || !prev.UpdatedAt.Equal(j.UpdatedAt) || prev.ErrorMessage != j.ErrorMessage {
			if j.Status == string(db.JobStatusCompleted) || j.Status == string(db.JobStatusFailed) {
				changed = append(changed, j)
			}
		}
	}
	return changed
}

func (h *OutfitHandler) renderOutfitAIJobEvent(ctx context.Context, job service.JobListRow) (string, error) {
	switch job.Kind {
	case service.OutfitSuggestJobKind:
		if job.Status == string(db.JobStatusFailed) {
			return renderComponent(ctx, pages.OutfitAISuggestErrorEvent(firstNonEmpty(job.ErrorMessage, "AI suggestion unavailable. Please try again.")))
		}
		var suggestion ai.OutfitSuggestion
		if err := json.Unmarshal(job.Result, &suggestion); err != nil {
			return "", fmt.Errorf("failed to decode suggest result: %w", err)
		}

		items, err := h.service.ListItemsForBuilder(ctx)
		if err != nil {
			return renderComponent(ctx, pages.OutfitAISuggestErrorEvent("Failed to load wardrobe items. Please try again."))
		}
		itemMap := make(map[string]db.Item, len(items))
		for _, it := range items {
			itemMap[it.ID.String()] = it
		}

		var selected []db.Item
		reasons := make(map[string]string)
		for _, si := range suggestion.Items {
			if it, ok := itemMap[si.ID]; ok {
				selected = append(selected, it)
				reasons[si.ID] = si.Reason
			}
		}

		return renderComponent(ctx, pages.OutfitAISuggestAppliedEvent(selected, suggestion.Name, suggestion.Description, reasons))

	case service.OutfitRateJobKind:
		if job.Status == string(db.JobStatusFailed) {
			return renderComponent(ctx, pages.OutfitAIRateErrorEvent(firstNonEmpty(job.ErrorMessage, "AI rating unavailable. Please try again.")))
		}
		var rating ai.OutfitRating
		if err := json.Unmarshal(job.Result, &rating); err != nil {
			return "", fmt.Errorf("failed to decode rate result: %w", err)
		}
		return renderComponent(ctx, pages.OutfitAIRateAppliedEvent(rating))
	default:
		return "", nil
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func renderComponent(ctx context.Context, c templ.Component) (string, error) {
	var buf bytes.Buffer
	if err := c.Render(ctx, &buf); err != nil {
		return "", fmt.Errorf("failed to render component: %w", err)
	}
	return buf.String(), nil
}
