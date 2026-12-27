package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

type OutfitAIEventType string

const outfitRatingUnavailableMessage = "AI rating unavailable. Please try again."

const (
	OutfitAIEventSuggestApplied OutfitAIEventType = "suggest.applied"
	OutfitAIEventSuggestFailed  OutfitAIEventType = "suggest.failed"
	OutfitAIEventRateApplied    OutfitAIEventType = "rate.applied"
	OutfitAIEventRateFailed     OutfitAIEventType = "rate.failed"
)

type OutfitAISuggestedItem struct {
	Item   Item
	Reason string
}

type OutfitAISuggestionView struct {
	Name        string
	Description string
	Items       []OutfitAISuggestedItem
}

type OutfitAIEvent struct {
	ID         uuid.UUID
	Type       OutfitAIEventType
	Message    string
	Suggestion *OutfitAISuggestionView
	Rating     *OutfitRatingResult
	UpdatedAt  time.Time
}

func (s *OutfitService) ListRecentOutfitAIEvents(ctx context.Context, userID uuid.UUID, limit int32) ([]OutfitAIEvent, error) {
	if limit <= 0 {
		limit = 10
	}

	workflow := newJobWorkflow(s.jobs)
	suggestRows, err := workflow.listRecentByKind(ctx, userID, OutfitSuggestJobKind, limit)
	if err != nil {
		return nil, err
	}
	rateRows, err := workflow.listRecentByKind(ctx, userID, OutfitRateJobKind, limit)
	if err != nil {
		return nil, err
	}

	items, err := s.ListItemsForBuilder(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list items for outfit ai events: %w", err)
	}
	itemMap := make(map[string]Item, len(items))
	for _, item := range items {
		itemMap[item.ID.String()] = item
	}

	events := make([]OutfitAIEvent, 0, len(suggestRows)+len(rateRows))
	for _, row := range suggestRows {
		event, ok, err := outfitSuggestEventFromSnapshot(row, itemMap)
		if err != nil {
			return nil, err
		}
		if ok {
			events = append(events, event)
		}
	}
	for _, row := range rateRows {
		if row.ResourceType == outfitRatingResource {
			continue
		}
		event, ok, err := outfitRateEventFromSnapshot(row)
		if err != nil {
			s.logger.WarnContext(ctx, "stored outfit rating is unreadable", slog.String("job_id", row.ID.String()), slog.Any("error", err))
		}
		if ok {
			events = append(events, event)
		}
	}

	sort.Slice(events, func(i, j int) bool {
		return events[i].UpdatedAt.After(events[j].UpdatedAt)
	})

	return events, nil
}

func outfitSuggestEventFromSnapshot(row JobSnapshot, itemMap map[string]Item) (OutfitAIEvent, bool, error) {
	if jobDismissed(row.Payload) {
		return OutfitAIEvent{}, false, nil
	}
	switch row.Status {
	case JobStatusFailed:
		return OutfitAIEvent{
			ID:        row.ID,
			Type:      OutfitAIEventSuggestFailed,
			Message:   firstNonEmpty(row.ErrorMessage, "AI suggestion unavailable. Please try again."),
			UpdatedAt: row.UpdatedAt,
		}, true, nil
	case JobStatusCompleted:
		var suggestion ai.OutfitSuggestion
		if err := json.Unmarshal(row.Result, &suggestion); err != nil {
			return OutfitAIEvent{}, false, fmt.Errorf("failed to decode suggest result: %w", err)
		}

		selected := make([]OutfitAISuggestedItem, 0, len(suggestion.Items))
		for _, suggested := range suggestion.Items {
			item, ok := itemMap[suggested.ID]
			if !ok {
				continue
			}
			selected = append(selected, OutfitAISuggestedItem{Item: item, Reason: suggested.Reason})
		}

		return OutfitAIEvent{
			ID:   row.ID,
			Type: OutfitAIEventSuggestApplied,
			Suggestion: &OutfitAISuggestionView{
				Name:        suggestion.Name,
				Description: suggestion.Description,
				Items:       selected,
			},
			UpdatedAt: row.UpdatedAt,
		}, true, nil
	default:
		return OutfitAIEvent{}, false, nil
	}
}

func outfitRateEventFromSnapshot(row JobSnapshot) (OutfitAIEvent, bool, error) {
	switch row.Status {
	case JobStatusFailed:
		return OutfitAIEvent{
			ID:        row.ID,
			Type:      OutfitAIEventRateFailed,
			Message:   firstNonEmpty(row.ErrorMessage, outfitRatingUnavailableMessage),
			UpdatedAt: row.UpdatedAt,
		}, true, nil
	case JobStatusCompleted:
		rating, err := decodeOutfitRatingResult(row.Result)
		if err != nil {
			return OutfitAIEvent{
				ID:        row.ID,
				Type:      OutfitAIEventRateFailed,
				Message:   outfitRatingUnavailableMessage,
				UpdatedAt: row.UpdatedAt,
			}, true, err
		}
		return OutfitAIEvent{
			ID:        row.ID,
			Type:      OutfitAIEventRateApplied,
			Rating:    &rating,
			UpdatedAt: row.UpdatedAt,
		}, true, nil
	default:
		return OutfitAIEvent{}, false, nil
	}
}
