package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

const (
	FormalityBackfillJobKind  = "item.formality_backfill"
	MaxFormalityBackfillItems = 400
)

var ErrNothingToBackfill = errors.New("no items are missing formality")

type FormalityBackfillStore interface {
	ListItemsMissingFormality(ctx context.Context, limit int) ([]Item, error)
	CountItemsMissingFormality(ctx context.Context) (int, error)
	ListPendingFormalityItems(ctx context.Context, ids []uuid.UUID) ([]Item, error)
	ReviewItemFormality(ctx context.Context, choices []FormalitySuggestion) (int, error)
}

type FormalityBackfillJobStore interface {
	jobLifecycleStore
}

type FormalityBackfillDispatcher interface {
	EnqueueFormalityBackfill(ctx context.Context, input EnqueueFormalityBackfillInput) (JobSnapshot, error)
}

type EnqueueFormalityBackfillInput struct {
	Job CreateJobInput
}

type FormalityBackfillServiceInput struct {
	Logger     *slog.Logger
	Items      FormalityBackfillStore
	Suggester  FormalitySuggester
	Jobs       FormalityBackfillJobStore
	Dispatcher FormalityBackfillDispatcher
}

type FormalityBackfillService struct {
	logger     *slog.Logger
	items      FormalityBackfillStore
	suggester  FormalitySuggester
	jobs       FormalityBackfillJobStore
	dispatcher FormalityBackfillDispatcher
}

func NewFormalityBackfillService(input FormalityBackfillServiceInput) *FormalityBackfillService {
	return &FormalityBackfillService{
		logger:     input.Logger,
		items:      input.Items,
		suggester:  input.Suggester,
		jobs:       input.Jobs,
		dispatcher: input.Dispatcher,
	}
}

type FormalityBackfillStatus int

const (
	FormalityBackfillNone FormalityBackfillStatus = iota
	FormalityBackfillRunning
	FormalityBackfillDone
	FormalityBackfillFailed
)

type FormalitySuggestion struct {
	ItemID    uuid.UUID `json:"item_id"`
	Formality string    `json:"formality"`
}

type FormalityBackfillState struct {
	Status      FormalityBackfillStatus
	Suggestions []FormalitySuggestion
	Message     string
	UpdatedAt   time.Time
}

type formalityBackfillResult struct {
	Suggestions []FormalitySuggestion `json:"suggestions"`
}

const formalityBackfillFailed = "AI couldn't suggest formality right now. Try again in a moment."

func (s *FormalityBackfillService) latestJob(ctx context.Context, userID uuid.UUID) (*JobSnapshot, error) {
	rows, err := newJobWorkflow(s.jobs).listRecentByKind(ctx, userID, FormalityBackfillJobKind, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (s *FormalityBackfillService) Latest(ctx context.Context, userID uuid.UUID) (FormalityBackfillState, error) {
	state, _, err := s.latestState(ctx, userID)
	return state, err
}

func (s *FormalityBackfillService) latestState(ctx context.Context, userID uuid.UUID) (FormalityBackfillState, []Item, error) {
	row, err := s.latestJob(ctx, userID)
	if err != nil || row == nil {
		return FormalityBackfillState{}, nil, err
	}

	state := FormalityBackfillState{UpdatedAt: row.UpdatedAt}
	switch row.Status {
	case JobStatusCompleted:
		var result formalityBackfillResult
		if err := json.Unmarshal(row.Result, &result); err != nil {
			return FormalityBackfillState{}, nil, fmt.Errorf("failed to decode formality suggestions: %w", err)
		}
		suggestions, items, err := s.pendingSuggestions(ctx, result.Suggestions)
		if err != nil {
			return FormalityBackfillState{}, nil, err
		}
		if len(suggestions) == 0 {
			return FormalityBackfillState{}, nil, nil
		}
		state.Status = FormalityBackfillDone
		state.Suggestions = suggestions
		return state, items, nil
	case JobStatusFailed:
		state.Status = FormalityBackfillFailed
		state.Message = row.ErrorMessage
	default:
		state.Status = FormalityBackfillRunning
	}
	return state, nil, nil
}

func (s *FormalityBackfillService) pendingSuggestions(ctx context.Context, suggestions []FormalitySuggestion) ([]FormalitySuggestion, []Item, error) {
	if len(suggestions) == 0 {
		return nil, nil, nil
	}
	ids := make([]uuid.UUID, len(suggestions))
	for i, suggestion := range suggestions {
		ids[i] = suggestion.ItemID
	}
	items, err := s.items.ListPendingFormalityItems(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list pending formality items: %w", err)
	}
	pending := make(map[uuid.UUID]bool, len(items))
	for _, item := range items {
		pending[item.ID] = true
	}
	out := make([]FormalitySuggestion, 0, len(items))
	for _, suggestion := range suggestions {
		if pending[suggestion.ItemID] {
			out = append(out, suggestion)
		}
	}
	return out, items, nil
}

type FormalityReviewRow struct {
	Item      Item
	Suggested string
}

type FormalityReview struct {
	State   FormalityBackfillState
	Rows    []FormalityReviewRow
	Missing int
}

func (s *FormalityBackfillService) Review(ctx context.Context, userID uuid.UUID) (FormalityReview, error) {
	state, items, err := s.latestState(ctx, userID)
	if err != nil {
		return FormalityReview{}, err
	}
	missing, err := s.MissingFormalityCount(ctx)
	if err != nil {
		return FormalityReview{}, err
	}
	review := FormalityReview{State: state, Missing: missing}
	byID := make(map[uuid.UUID]Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	for _, suggestion := range state.Suggestions {
		if item, ok := byID[suggestion.ItemID]; ok {
			review.Rows = append(review.Rows, FormalityReviewRow{Item: item, Suggested: suggestion.Formality})
		}
	}
	return review, nil
}

func (s *FormalityBackfillService) MissingFormalityCount(ctx context.Context) (int, error) {
	n, err := s.items.CountItemsMissingFormality(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to count items missing formality: %w", err)
	}
	return n, nil
}

func (s *FormalityBackfillService) Enqueue(ctx context.Context, userID uuid.UUID) error {
	row, err := s.latestJob(ctx, userID)
	if err != nil {
		return err
	}
	if row != nil && row.Status != JobStatusCompleted && row.Status != JobStatusFailed {
		return nil
	}

	missing, err := s.MissingFormalityCount(ctx)
	if err != nil {
		return err
	}
	if missing == 0 {
		return ErrNothingToBackfill
	}

	if _, err := s.dispatcher.EnqueueFormalityBackfill(ctx, EnqueueFormalityBackfillInput{
		Job: CreateJobInput{UserID: userID, Label: "formality", Payload: []byte(`{}`)},
	}); err != nil {
		return fmt.Errorf("failed to enqueue formality backfill job: %w", err)
	}
	return nil
}

func (s *FormalityBackfillService) Process(ctx context.Context, jobID uuid.UUID) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, jobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
		return fmt.Errorf("failed to mark formality backfill job processing: %w", err)
	}

	defer func() {
		if err != nil {
			_, _ = workflow.markFailed(ctx, jobID, formalityBackfillFailed)
		}
	}()

	items, err := s.items.ListItemsMissingFormality(ctx, MaxFormalityBackfillItems)
	if err != nil {
		return fmt.Errorf("failed to list items missing formality: %w", err)
	}

	result := formalityBackfillResult{Suggestions: []FormalitySuggestion{}}
	failed, batches := 0, 0
	for start := 0; start < len(items); start += ai.MaxFormalityBatch {
		batch := items[start:min(start+ai.MaxFormalityBatch, len(items))]
		batches++
		in := make([]ai.FormalityItem, len(batch))
		for i, item := range batch {
			in[i] = formalityItem(item)
		}
		got, err := s.suggester.SuggestFormality(ctx, in)
		if err != nil {
			failed++
			s.logger.WarnContext(ctx, "failed to suggest formality batch", "job_id", jobID, "batch", batches, "size", len(batch), "error", err)
			continue
		}
		for _, item := range batch {
			value, _ := ParseFormality(got[item.ID.String()])
			result.Suggestions = append(result.Suggestions, FormalitySuggestion{ItemID: item.ID, Formality: value})
		}
	}
	if batches > 0 && failed == batches {
		return fmt.Errorf("failed to suggest formality: all %d batches failed", batches)
	}

	raw, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("failed to marshal formality suggestions: %w", err)
	}
	if err := workflow.markCompleted(ctx, jobID, raw, "", uuid.Nil); err != nil {
		return fmt.Errorf("failed to mark formality backfill job completed: %w", err)
	}
	return nil
}

type AcceptFormalityInput struct {
	Choices []FormalitySuggestion
}

func (s *FormalityBackfillService) Accept(ctx context.Context, in AcceptFormalityInput) (int, error) {
	if len(in.Choices) == 0 || len(in.Choices) > MaxFormalityBackfillItems {
		return 0, fmt.Errorf("%w: choose 1-%d items", ErrInvalidFormality, MaxFormalityBackfillItems)
	}
	choices := make([]FormalitySuggestion, len(in.Choices))
	for i, choice := range in.Choices {
		value, err := normalizeFormality(choice.Formality)
		if err != nil {
			return 0, err
		}
		choices[i] = FormalitySuggestion{ItemID: choice.ItemID, Formality: value}
	}
	n, err := s.items.ReviewItemFormality(ctx, choices)
	if err != nil {
		return 0, fmt.Errorf("failed to save formality review: %w", err)
	}
	return n, nil
}
