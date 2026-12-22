package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

const (
	WardrobeAnalyzeJobKind = "wardrobe.analyze"
	maxAnalysisItems       = 200
)

var ErrEmptyWardrobe = errors.New("wardrobe is empty")

type WardrobeAnalyzer interface {
	AnalyzeWardrobe(ctx context.Context, items []ai.WardrobeItem) (ai.WardrobeAnalysis, error)
}

type WardrobeAnalysisJobStore interface {
	jobLifecycleStore
}

type WardrobeAnalysisDispatcher interface {
	EnqueueWardrobeAnalyze(ctx context.Context, input EnqueueWardrobeAnalyzeInput) (JobSnapshot, error)
}

type EnqueueWardrobeAnalyzeInput struct {
	Job CreateJobInput
}

type WardrobeAnalysisServiceInput struct {
	Items      ItemLister
	Analyzer   WardrobeAnalyzer
	Jobs       WardrobeAnalysisJobStore
	Dispatcher WardrobeAnalysisDispatcher
}

type WardrobeAnalysisService struct {
	items      ItemLister
	analyzer   WardrobeAnalyzer
	jobs       WardrobeAnalysisJobStore
	dispatcher WardrobeAnalysisDispatcher
}

func NewWardrobeAnalysisService(input WardrobeAnalysisServiceInput) *WardrobeAnalysisService {
	return &WardrobeAnalysisService{
		items:      input.Items,
		analyzer:   input.Analyzer,
		jobs:       input.Jobs,
		dispatcher: input.Dispatcher,
	}
}

type WardrobeAnalysisStatus int

const (
	WardrobeAnalysisNone WardrobeAnalysisStatus = iota
	WardrobeAnalysisRunning
	WardrobeAnalysisDone
	WardrobeAnalysisFailed
)

type WardrobeAnalysisState struct {
	Status    WardrobeAnalysisStatus
	Result    ai.WardrobeAnalysis
	Message   string
	UpdatedAt time.Time
}

const wardrobeAnalysisFailed = "AI couldn't analyse your wardrobe right now. Try again in a moment."

func (s *WardrobeAnalysisService) LatestWardrobeAnalysis(ctx context.Context, userID uuid.UUID) (WardrobeAnalysisState, error) {
	rows, err := newJobWorkflow(s.jobs).listRecentByKind(ctx, userID, WardrobeAnalyzeJobKind, 1)
	if err != nil {
		return WardrobeAnalysisState{}, err
	}
	if len(rows) == 0 {
		return WardrobeAnalysisState{}, nil
	}

	row := rows[0]
	state := WardrobeAnalysisState{UpdatedAt: row.UpdatedAt}
	switch row.Status {
	case JobStatusCompleted:
		if err := json.Unmarshal(row.Result, &state.Result); err != nil {
			return WardrobeAnalysisState{}, fmt.Errorf("failed to decode wardrobe analysis: %w", err)
		}
		state.Status = WardrobeAnalysisDone
	case JobStatusFailed:
		state.Status = WardrobeAnalysisFailed
		state.Message = row.ErrorMessage
	default:
		state.Status = WardrobeAnalysisRunning
	}
	return state, nil
}

func (s *WardrobeAnalysisService) EnqueueWardrobeAnalysis(ctx context.Context, userID uuid.UUID) error {
	latest, err := s.LatestWardrobeAnalysis(ctx, userID)
	if err != nil {
		return err
	}
	if latest.Status == WardrobeAnalysisRunning {
		return nil
	}

	items, err := s.items.ListItems(ctx)
	if err != nil {
		return fmt.Errorf("failed to list items: %w", err)
	}
	if len(items) == 0 {
		return ErrEmptyWardrobe
	}

	if _, err := s.dispatcher.EnqueueWardrobeAnalyze(ctx, EnqueueWardrobeAnalyzeInput{
		Job: CreateJobInput{UserID: userID, Label: "analyze", Payload: []byte(`{}`)},
	}); err != nil {
		return fmt.Errorf("failed to enqueue wardrobe analysis job: %w", err)
	}
	return nil
}

func (s *WardrobeAnalysisService) ProcessWardrobeAnalysisJob(ctx context.Context, jobID uuid.UUID) (err error) {
	workflow := newJobWorkflow(s.jobs)
	if err := workflow.markProcessing(ctx, jobID); err != nil {
		if errors.Is(err, ErrJobAlreadyCompleted) {
			return nil
		}
		return fmt.Errorf("failed to mark wardrobe analysis job processing: %w", err)
	}

	defer func() {
		if err != nil {
			_, _ = workflow.markFailed(ctx, jobID, wardrobeAnalysisFailed)
		}
	}()

	items, err := s.items.ListItems(ctx)
	if err != nil {
		return fmt.Errorf("failed to list items: %w", err)
	}

	analysis, err := s.analyzer.AnalyzeWardrobe(ctx, analysisItems(items))
	if err != nil {
		return fmt.Errorf("failed to analyse wardrobe: %w", err)
	}

	result, err := json.Marshal(analysis)
	if err != nil {
		return fmt.Errorf("failed to marshal wardrobe analysis: %w", err)
	}

	if err := workflow.markCompleted(ctx, jobID, result, "", uuid.Nil); err != nil {
		return fmt.Errorf("failed to mark wardrobe analysis job completed: %w", err)
	}
	return nil
}

func analysisItems(items []Item) []ai.WardrobeItem {
	newest := slices.Clone(items)
	slices.SortStableFunc(newest, func(a, b Item) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	limit := min(len(newest), maxAnalysisItems)
	out := make([]ai.WardrobeItem, 0, limit)
	for _, item := range newest[:limit] {
		var materials []string
		if len(item.Materials) > 0 {
			materials = make([]string, 0, len(item.Materials))
			for _, m := range item.Materials {
				materials = append(materials, m.Name)
			}
		}
		out = append(out, ai.WardrobeItem{
			Name:          item.Name,
			Category:      item.Category,
			Color:         item.Color,
			Brand:         item.Brand,
			Wears:         item.WearCount,
			Description:   item.Description,
			Materials:     materials,
			Size:          item.Size.Label(),
			AccessoryType: item.AccessoryType,
			OuterwearType: item.OuterwearType,
		})
	}
	return out
}
