package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
)

const (
	OutfitSuggestJobKind = "outfit.suggest"
	OutfitRateJobKind    = "outfit.rate"

	outfitSuggestFailedMessage = "AI couldn't suggest an outfit right now. Try again in a moment."
	outfitRateFailedMessage    = "AI couldn't rate this outfit right now. Try again in a moment."
	outfitSuggestEmptyMessage  = "AI couldn't find a good combination this time. Try again or add a tag."
)

var ErrEmptySuggestion = errors.New("ai suggested no items")

type OutfitJobStore interface {
	jobLifecycleStore
}

type OutfitJobDispatcher interface {
	EnqueueOutfitSuggest(ctx context.Context, input EnqueueOutfitSuggestInput) (int64, error)
	EnqueueOutfitRate(ctx context.Context, input EnqueueOutfitRateInput) (int64, error)
}

type EnqueueOutfitSuggestInput struct {
	UserID uuid.UUID
	JobID  uuid.UUID
	Tags   []string
}

func (s *OutfitService) EnqueueSuggestOutfit(ctx context.Context, userID uuid.UUID, rawTags []string) (uuid.UUID, error) {
	tags, err := NormalizeTags(rawTags)
	if err != nil {
		return uuid.Nil, err
	}
	payload, err := jobpayloads.MarshalOutfitSuggestState(jobpayloads.OutfitSuggestState{Tags: tags})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to marshal suggest payload: %w", err)
	}

	workflow := newJobWorkflow(s.jobs)
	jobRow, err := workflow.createPending(ctx, userID, OutfitSuggestJobKind, strings.Join(tags, ", "), payload)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create suggest job: %w", err)
	}

	riverJobID, err := s.dispatcher.EnqueueOutfitSuggest(ctx, EnqueueOutfitSuggestInput{UserID: userID, JobID: jobRow.ID, Tags: tags})
	if err != nil {
		_, _ = workflow.markFailed(ctx, jobRow.ID, outfitSuggestFailedMessage)
		return uuid.Nil, fmt.Errorf("failed to enqueue suggest job: %w", err)
	}

	if _, err := workflow.markQueued(ctx, jobRow.ID, riverJobID); err != nil {
		return uuid.Nil, fmt.Errorf("failed to mark suggest job queued: %w", err)
	}

	return jobRow.ID, nil
}

type EnqueueOutfitRateInput struct {
	UserID  uuid.UUID
	JobID   uuid.UUID
	ItemIDs []uuid.UUID
}

func (s *OutfitService) EnqueueRateOutfit(ctx context.Context, userID uuid.UUID, itemIDs []uuid.UUID) (uuid.UUID, error) {
	payload, err := jobpayloads.MarshalOutfitRateState(jobpayloads.OutfitRateState{ItemIDs: itemIDs})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to marshal rate payload: %w", err)
	}

	workflow := newJobWorkflow(s.jobs)
	jobRow, err := workflow.createPending(ctx, userID, OutfitRateJobKind, "rate", payload)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create rate job: %w", err)
	}

	riverJobID, err := s.dispatcher.EnqueueOutfitRate(ctx, EnqueueOutfitRateInput{UserID: userID, JobID: jobRow.ID, ItemIDs: itemIDs})
	if err != nil {
		_, _ = workflow.markFailed(ctx, jobRow.ID, outfitRateFailedMessage)
		return uuid.Nil, fmt.Errorf("failed to enqueue rate job: %w", err)
	}

	if _, err := workflow.markQueued(ctx, jobRow.ID, riverJobID); err != nil {
		return uuid.Nil, fmt.Errorf("failed to mark rate job queued: %w", err)
	}

	return jobRow.ID, nil
}

type ProcessSuggestOutfitJobInput struct {
	JobID uuid.UUID
	Tags  []string
}

func (s *OutfitService) ProcessSuggestOutfitJob(ctx context.Context, input ProcessSuggestOutfitJobInput) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, input.JobID); err != nil {
		return fmt.Errorf("failed to mark suggest job processing: %w", err)
	}

	defer func() {
		if err == nil {
			return
		}
		message := outfitSuggestFailedMessage
		if errors.Is(err, ErrEmptySuggestion) {
			message = outfitSuggestEmptyMessage
		}
		_, _ = workflow.markFailed(ctx, input.JobID, message)
	}()

	suggestion, err := s.SuggestOutfit(ctx, input.Tags)
	if err != nil {
		return err
	}
	if len(suggestion.Items) == 0 {
		return ErrEmptySuggestion
	}

	resultJSON, err := json.Marshal(suggestion)
	if err != nil {
		return fmt.Errorf("failed to marshal suggestion result: %w", err)
	}

	if err := workflow.markCompleted(ctx, input.JobID, resultJSON, "", uuid.Nil); err != nil {
		return fmt.Errorf("failed to mark suggest job completed: %w", err)
	}

	return nil
}

type ProcessRateOutfitJobInput struct {
	JobID   uuid.UUID
	ItemIDs []uuid.UUID
}

func (s *OutfitService) ProcessRateOutfitJob(ctx context.Context, input ProcessRateOutfitJobInput) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, input.JobID); err != nil {
		return fmt.Errorf("failed to mark rate job processing: %w", err)
	}

	defer func() {
		if err == nil {
			return
		}
		_, _ = workflow.markFailed(ctx, input.JobID, outfitRateFailedMessage)
	}()

	rating, err := s.RateOutfit(ctx, input.ItemIDs)
	if err != nil {
		return err
	}

	resultJSON, err := json.Marshal(rating)
	if err != nil {
		return fmt.Errorf("failed to marshal rating result: %w", err)
	}

	if err := workflow.markCompleted(ctx, input.JobID, resultJSON, "", uuid.Nil); err != nil {
		return fmt.Errorf("failed to mark rate job completed: %w", err)
	}

	return nil
}
