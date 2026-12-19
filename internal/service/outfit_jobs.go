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
	EnqueueOutfitSuggest(ctx context.Context, input EnqueueOutfitSuggestInput) (JobSnapshot, error)
	EnqueueOutfitRate(ctx context.Context, input EnqueueOutfitRateInput) (JobSnapshot, error)
}

type EnqueueOutfitSuggestInput struct {
	Job         CreateJobInput
	Tags        []string
	KeepItemIDs []uuid.UUID
	Category    string
}

type SuggestOutfitRequest struct {
	Tags        []string
	KeepItemIDs []uuid.UUID
	Category    string
}

func (s *OutfitService) EnqueueSuggestOutfit(ctx context.Context, userID uuid.UUID, req SuggestOutfitRequest) (uuid.UUID, error) {
	tags, err := NormalizeTags(req.Tags)
	if err != nil {
		return uuid.Nil, err
	}
	payload, err := jobpayloads.MarshalOutfitSuggestState(jobpayloads.OutfitSuggestState{
		Tags: tags, KeepItemIDs: req.KeepItemIDs, Category: req.Category,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to marshal suggest payload: %w", err)
	}

	jobRow, err := s.dispatcher.EnqueueOutfitSuggest(ctx, EnqueueOutfitSuggestInput{
		Job:         CreateJobInput{UserID: userID, Label: strings.Join(tags, ", "), Payload: payload},
		Tags:        tags,
		KeepItemIDs: req.KeepItemIDs,
		Category:    req.Category,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to enqueue suggest job: %w", err)
	}

	return jobRow.ID, nil
}

type EnqueueOutfitRateInput struct {
	Job     CreateJobInput
	ItemIDs []uuid.UUID
}

func (s *OutfitService) EnqueueRateOutfit(ctx context.Context, userID uuid.UUID, itemIDs []uuid.UUID) (uuid.UUID, error) {
	payload, err := jobpayloads.MarshalOutfitRateState(jobpayloads.OutfitRateState{ItemIDs: itemIDs})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to marshal rate payload: %w", err)
	}

	jobRow, err := s.dispatcher.EnqueueOutfitRate(ctx, EnqueueOutfitRateInput{
		Job: CreateJobInput{UserID: userID, Label: "rate", Payload: payload}, ItemIDs: itemIDs,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to enqueue rate job: %w", err)
	}

	return jobRow.ID, nil
}

type ProcessSuggestOutfitJobInput struct {
	JobID   uuid.UUID
	Request SuggestOutfitRequest
}

func (s *OutfitService) ProcessSuggestOutfitJob(ctx context.Context, input ProcessSuggestOutfitJobInput) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, input.JobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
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

	suggestion, err := s.SuggestOutfit(ctx, input.Request)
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
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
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

	resultJSON, err := json.Marshal(newOutfitRatingResult(rating))
	if err != nil {
		return fmt.Errorf("failed to marshal rating result: %w", err)
	}

	if err := workflow.markCompleted(ctx, input.JobID, resultJSON, "", uuid.Nil); err != nil {
		return fmt.Errorf("failed to mark rate job completed: %w", err)
	}

	return nil
}
