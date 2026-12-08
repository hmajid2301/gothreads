package sse

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func diffEvents(previous map[string]service.OutfitAIEvent, current []service.OutfitAIEvent) []service.OutfitAIEvent {
	var changed []service.OutfitAIEvent
	for _, event := range current {
		prev, ok := previous[event.ID.String()]
		if !ok || !prev.UpdatedAt.Equal(event.UpdatedAt) {
			changed = append(changed, event)
		}
	}
	return changed
}

// baselineEvents returns the events last updated before since, keyed by ID, so
// diffEvents treats them as already sent.
func baselineEvents(events []service.OutfitAIEvent, since time.Time) map[string]service.OutfitAIEvent {
	seen := make(map[string]service.OutfitAIEvent, len(events))
	for _, event := range events {
		if event.UpdatedAt.Before(since) {
			seen[event.ID.String()] = event
		}
	}
	return seen
}

func (h *OutfitHandler) renderOutfitAIEvent(ctx context.Context, event service.OutfitAIEvent) (string, error) {
	return renderOutfitAIEvent(ctx, event)
}

func renderOutfitAIEvent(ctx context.Context, event service.OutfitAIEvent) (string, error) {
	switch event.Type {
	case service.OutfitAIEventSuggestApplied:
		if event.Suggestion == nil {
			return "", nil
		}
		selected := make([]service.Item, 0, len(event.Suggestion.Items))
		reasons := make(map[string]string, len(event.Suggestion.Items))
		for _, item := range event.Suggestion.Items {
			selected = append(selected, item.Item)
			reasons[item.Item.ID.String()] = item.Reason
		}
		return renderSSEComponent(ctx, pages.OutfitAISuggestAppliedEvent(selected, event.Suggestion.Name, event.Suggestion.Description, reasons))
	case service.OutfitAIEventSuggestFailed:
		return renderSSEComponent(ctx, pages.OutfitAISuggestErrorEvent(event.Message))
	case service.OutfitAIEventRateApplied:
		if event.Rating == nil {
			return "", nil
		}
		return renderSSEComponent(ctx, pages.OutfitAIRateAppliedEvent(*event.Rating))
	case service.OutfitAIEventRateFailed:
		return renderSSEComponent(ctx, pages.OutfitAIRateErrorEvent(event.Message))
	default:
		return "", nil
	}
}

func renderSSEComponent(ctx context.Context, component templ.Component) (string, error) {
	var buf bytes.Buffer
	if err := component.Render(ctx, &buf); err != nil {
		return "", fmt.Errorf("failed to render component: %w", err)
	}
	return buf.String(), nil
}
