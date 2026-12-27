package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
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
	GetJob(ctx context.Context, userID, jobID uuid.UUID) (JobSnapshot, error)
	GetCurrentOutfitRatingAttempt(ctx context.Context, userID, outfitID uuid.UUID) (JobSnapshot, error)
	ListCompletedOutfitRatings(ctx context.Context, userID, outfitID uuid.UUID) ([]JobSnapshot, error)
	ListCompletedRatingsForOutfits(ctx context.Context, userID uuid.UUID, outfitIDs []uuid.UUID) ([]JobSnapshot, error)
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
	Brief       string
	Trip        jobpayloads.OutfitSuggestTrip
}

type SuggestOutfitRequest struct {
	Tags        []string
	KeepItemIDs []uuid.UUID
	Category    string
	Brief       string
	Context     string
	Weather     string
	Season      string
	OnlyItemIDs []uuid.UUID
	Day         time.Time
}

func (s *OutfitService) EnqueueSuggestOutfit(ctx context.Context, userID uuid.UUID, req SuggestOutfitRequest) (uuid.UUID, error) {
	tags, err := NormalizeTags(req.Tags)
	if err != nil {
		return uuid.Nil, err
	}
	payload, err := jobpayloads.MarshalOutfitSuggestState(jobpayloads.OutfitSuggestState{
		Tags: tags, KeepItemIDs: req.KeepItemIDs, Category: req.Category, Brief: req.Brief, Trip: req.trip(),
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to marshal suggest payload: %w", err)
	}

	jobRow, err := s.dispatcher.EnqueueOutfitSuggest(ctx, EnqueueOutfitSuggestInput{
		Job:         CreateJobInput{UserID: userID, Label: strings.Join(tags, ", "), Payload: payload},
		Tags:        tags,
		KeepItemIDs: req.KeepItemIDs,
		Category:    req.Category,
		Brief:       req.Brief,
		Trip:        req.trip(),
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

type RateOutfitRequest struct {
	UserID   uuid.UUID
	OutfitID uuid.UUID
	ItemIDs  []uuid.UUID
}

func (s *OutfitService) EnqueueRateOutfit(ctx context.Context, in RateOutfitRequest) (uuid.UUID, error) {
	if in.OutfitID == uuid.Nil {
		return uuid.Nil, ErrOutfitNotFound
	}
	if err := s.checkRatingOutfitOwner(ctx, in.UserID, in.OutfitID); err != nil {
		return uuid.Nil, err
	}
	in.ItemIDs = slices.Compact(slices.SortedFunc(slices.Values(in.ItemIDs), func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	}))
	if _, err := s.selectedRatingItems(ctx, in.ItemIDs); err != nil {
		return uuid.Nil, err
	}
	job := CreateJobInput{UserID: in.UserID, Label: "rate", ResourceType: outfitRatingResource, ResourceID: in.OutfitID}
	payload, err := jobpayloads.MarshalOutfitRateState(jobpayloads.OutfitRateState{ItemIDs: in.ItemIDs})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to marshal rate payload: %w", err)
	}

	job.Payload = payload
	jobRow, err := s.dispatcher.EnqueueOutfitRate(ctx, EnqueueOutfitRateInput{Job: job, ItemIDs: in.ItemIDs})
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
		if errors.Is(err, ErrJobAlreadyCompleted) || aiJobCancelled(ctx, err) {
			return aiJobCancellationResult(err)
		}
		return fmt.Errorf("failed to mark suggest job processing: %w", err)
	}

	defer func() {
		if aiJobCancelled(ctx, err) {
			err = aiJobCancellationResult(err)
			return
		}
		if err == nil {
			return
		}
		message := outfitSuggestFailedMessage
		if errors.Is(err, ErrEmptySuggestion) {
			message = outfitSuggestEmptyMessage
		}
		if _, failedErr := workflow.markFailed(ctx, input.JobID, message); aiJobCancelled(ctx, failedErr) {
			err = aiJobCancellationResult(failedErr)
		}
	}()

	suggestion, err := s.SuggestOutfit(ctx, input.Request)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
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
	owner := identity.GetFromContext(ctx)
	if !owner.IsAuthenticated {
		return ErrNotFound
	}
	job, err := s.jobs.GetJob(ctx, owner.UserID, input.JobID)
	if aiJobCancelled(ctx, err) {
		return aiJobCancellationResult(err)
	}
	if err != nil {
		return fmt.Errorf("failed to get rating job: %w", err)
	}
	if job.Kind != OutfitRateJobKind {
		return ErrNotFound
	}
	if job.Status == JobStatusCompleted {
		return nil
	}
	if job.Status == JobStatusCancelled {
		return ErrJobCancelled
	}
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, input.JobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) || aiJobCancelled(ctx, err) {
			return aiJobCancellationResult(err)
		}
		return fmt.Errorf("failed to mark rate job processing: %w", err)
	}

	defer func() {
		if aiJobCancelled(ctx, err) {
			err = aiJobCancellationResult(err)
			return
		}
		if err == nil {
			return
		}
		statusCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if _, failedErr := workflow.markFailed(statusCtx, input.JobID, outfitRateFailedMessage); aiJobCancelled(ctx, failedErr) {
			err = aiJobCancellationResult(failedErr)
		}
	}()

	result, err := s.rateStoredSelection(ctx, RateOutfitRequest{UserID: owner.UserID, OutfitID: job.ResourceID, ItemIDs: input.ItemIDs}, job.Payload)
	if err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("failed to marshal rating result: %w", err)
	}

	if err := workflow.markCompleted(ctx, input.JobID, resultJSON, job.ResourceType, job.ResourceID); err != nil {
		return fmt.Errorf("failed to mark rate job completed: %w", err)
	}

	return nil
}

func (r SuggestOutfitRequest) trip() jobpayloads.OutfitSuggestTrip {
	trip := jobpayloads.OutfitSuggestTrip{Context: r.Context, Weather: r.Weather, Season: r.Season, OnlyItemIDs: r.OnlyItemIDs}
	if !r.Day.IsZero() {
		trip.Day = r.Day.Format(time.DateOnly)
	}
	return trip
}
