package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

const WantFitJobKind = "want.fit"

type WantFitAnalyzer interface {
	SuggestWantFit(ctx context.Context, want ai.WantFitItem, items []ai.WardrobeItem) (string, error)
}

type WantFitStore interface {
	GetWant(ctx context.Context, id uuid.UUID) (Want, error)
	SetWantFitLine(ctx context.Context, wantID uuid.UUID, line string) error
}

type WantFitJobs interface {
	jobLifecycleStore
	GetJob(ctx context.Context, userID, jobID uuid.UUID) (JobSnapshot, error)
}

type WantFitDispatcher interface {
	EnqueueWantFit(ctx context.Context, input EnqueueWantFitInput) (JobSnapshot, error)
}

type EnqueueWantFitInput struct {
	Job    CreateJobInput
	WantID uuid.UUID
}

type WantFitServiceInput struct {
	Items      ItemLister
	Analyzer   WantFitAnalyzer
	Wants      WantFitStore
	Jobs       WantFitJobs
	Dispatcher WantFitDispatcher
}

type WantFitService struct {
	items      ItemLister
	analyzer   WantFitAnalyzer
	wants      WantFitStore
	jobs       WantFitJobs
	dispatcher WantFitDispatcher
}

func NewWantFitService(input WantFitServiceInput) *WantFitService {
	return &WantFitService{
		items:      input.Items,
		analyzer:   input.Analyzer,
		wants:      input.Wants,
		jobs:       input.Jobs,
		dispatcher: input.Dispatcher,
	}
}

const wantFitFailed = "AI couldn't work out how this fits right now. Try again in a moment."

func (s *WantFitService) EnqueueWantFit(ctx context.Context, userID, wantID uuid.UUID) (uuid.UUID, error) {
	if _, err := s.wants.GetWant(ctx, wantID); err != nil {
		return uuid.Nil, err
	}
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to list items: %w", err)
	}
	if len(items) == 0 {
		return uuid.Nil, ErrEmptyWardrobe
	}
	job, err := s.dispatcher.EnqueueWantFit(ctx, EnqueueWantFitInput{
		Job:    CreateJobInput{UserID: userID, Label: "How it fits", Payload: []byte(`{}`)},
		WantID: wantID,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to enqueue want fit job: %w", err)
	}
	return job.ID, nil
}

func (s *WantFitService) ProcessWantFitJob(ctx context.Context, jobID, wantID uuid.UUID) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, jobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
		return fmt.Errorf("failed to mark want fit job processing: %w", err)
	}

	defer func() {
		if err != nil {
			_, _ = workflow.markFailed(ctx, jobID, wantFitFailed)
		}
	}()

	want, err := s.wants.GetWant(ctx, wantID)
	if err != nil {
		return fmt.Errorf("failed to get want: %w", err)
	}

	items, err := s.items.ListItems(ctx)
	if err != nil {
		return fmt.Errorf("failed to list items: %w", err)
	}

	line, err := s.analyzer.SuggestWantFit(ctx, ai.WantFitItem{
		Name:     want.Name,
		Category: want.Category,
		Brand:    want.Brand,
		Notes:    want.Notes,
	}, analysisItems(items))
	if err != nil {
		return fmt.Errorf("failed to suggest want fit: %w", err)
	}

	if err := s.wants.SetWantFitLine(ctx, wantID, line); err != nil {
		return fmt.Errorf("failed to set want fit line: %w", err)
	}

	if err := workflow.markCompleted(ctx, jobID, nil, "want", wantID); err != nil {
		return fmt.Errorf("failed to mark want fit job completed: %w", err)
	}
	return nil
}

func (s *WantFitService) FitStatus(ctx context.Context, userID, jobID uuid.UUID) (string, error) {
	job, err := s.jobs.GetJob(ctx, userID, jobID)
	if err != nil {
		return "", fmt.Errorf("failed to get want fit job: %w", err)
	}
	return job.Status, nil
}
