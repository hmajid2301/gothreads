package service_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitWardrobeAnalysisService_Latest(t *testing.T) {
	t.Parallel()

	analysis := ai.WardrobeAnalysis{Summary: "Solid basics.", Tips: []string{"Layer more"}}
	result, err := json.Marshal(analysis)
	require.NoError(t, err)

	tests := []struct {
		name string
		rows []service.JobSnapshot
		want service.WardrobeAnalysisState
	}{
		{name: "never run", rows: nil, want: service.WardrobeAnalysisState{}},
		{name: "queued is running", rows: []service.JobSnapshot{{Status: service.JobStatusQueued}}, want: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisRunning}},
		{name: "failed", rows: []service.JobSnapshot{{Status: service.JobStatusFailed, ErrorMessage: "AI is down"}}, want: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisFailed, Message: "AI is down"}},
		{name: "completed decodes result", rows: []service.JobSnapshot{{Status: service.JobStatusCompleted, Result: result}}, want: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisDone, Result: analysis}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestWardrobeAnalysisService(t)
			userID := uuid.Must(uuid.NewV7())
			deps.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.WardrobeAnalyzeJobKind, int32(1)).Return(tt.rows, nil)

			got, err := svc.LatestWardrobeAnalysis(t.Context(), userID)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitWardrobeAnalysisService_Enqueue(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		setup   func(deps wardrobeAnalysisDeps)
		wantErr error
	}{
		{
			name: "already running does nothing",
			setup: func(deps wardrobeAnalysisDeps) {
				deps.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.WardrobeAnalyzeJobKind, int32(1)).
					Return([]service.JobSnapshot{{Status: service.JobStatusProcessing}}, nil)
			},
		},
		{
			name: "empty wardrobe is rejected",
			setup: func(deps wardrobeAnalysisDeps) {
				deps.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.WardrobeAnalyzeJobKind, int32(1)).Return(nil, nil)
				deps.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			},
			wantErr: service.ErrEmptyWardrobe,
		},
		{
			name: "creates and queues a job",
			setup: func(deps wardrobeAnalysisDeps) {
				deps.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.WardrobeAnalyzeJobKind, int32(1)).
					Return([]service.JobSnapshot{{Status: service.JobStatusCompleted, Result: []byte(`{}`)}}, nil)
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{{Name: "Tee"}}, nil)
				deps.jobs.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(in service.CreateJobInput) bool {
					return in.UserID == userID && in.Kind == service.WardrobeAnalyzeJobKind && in.Status == service.JobStatusPending
				})).Return(service.JobSnapshot{ID: jobID}, nil)
				deps.dispatcher.EXPECT().EnqueueWardrobeAnalyze(mock.Anything, service.EnqueueWardrobeAnalyzeInput{UserID: userID, JobID: jobID}).Return(int64(42), nil)
				deps.jobs.EXPECT().SetJobQueued(mock.Anything, jobID, int64(42)).Return(service.JobSnapshot{}, nil)
			},
		},
		{
			name: "dispatch failure marks the job failed",
			setup: func(deps wardrobeAnalysisDeps) {
				deps.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.WardrobeAnalyzeJobKind, int32(1)).Return(nil, nil)
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{{Name: "Tee"}}, nil)
				deps.jobs.EXPECT().CreateJob(mock.Anything, mock.Anything).Return(service.JobSnapshot{ID: jobID}, nil)
				deps.dispatcher.EXPECT().EnqueueWardrobeAnalyze(mock.Anything, mock.Anything).Return(int64(0), assert.AnError)
				deps.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, "Couldn't start the analysis. Try again in a moment.").Return(service.JobSnapshot{}, nil)
			},
			wantErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestWardrobeAnalysisService(t)
			tt.setup(deps)

			err := svc.EnqueueWardrobeAnalysis(t.Context(), userID)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitWardrobeAnalysisService_Process(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	items := []service.Item{{Name: "Tee", Category: "Tops", Color: "White", Brand: "Uniqlo", WearCount: 3, Price: &service.Money{Minor: 1000, Currency: "GBP"}}}
	wantItems := []ai.WardrobeItem{{Name: "Tee", Category: "Tops", Color: "White", Brand: "Uniqlo", Wears: 3}}
	analysis := ai.WardrobeAnalysis{Summary: "Solid basics."}

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	categoryOrdered := []service.Item{{Name: "Newest Coat", Category: "Outerwear", CreatedAt: base.Add(2 * time.Hour)}}
	for range 198 {
		categoryOrdered = append(categoryOrdered, service.Item{Name: "Coat", Category: "Outerwear", CreatedAt: base.Add(time.Hour)})
	}
	categoryOrdered = append(categoryOrdered,
		service.Item{Name: "Oldest Coat", Category: "Outerwear", CreatedAt: base},
		service.Item{Name: "New Boots", Category: "Shoes", CreatedAt: base.Add(3 * time.Hour)},
	)

	tests := []struct {
		name       string
		items      []service.Item
		aiErr      error
		wantErr    bool
		wantCapped bool
	}{
		{name: "stores the analysis", items: items},
		{name: "ai failure marks the job failed", items: items, aiErr: assert.AnError, wantErr: true},
		{name: "caps analysis at the newest 200 across categories", items: categoryOrdered, wantCapped: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestWardrobeAnalysisService(t)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			deps.items.EXPECT().ListItems(mock.Anything).Return(tt.items, nil)
			deps.analyzer.EXPECT().AnalyzeWardrobe(mock.Anything, mock.Anything).
				Run(func(_ context.Context, got []ai.WardrobeItem) {
					if !tt.wantCapped {
						assert.Equal(t, wantItems, got)
						return
					}
					require.Len(t, got, 200)
					assert.Equal(t, "New Boots", got[0].Name)
					assert.Equal(t, "Newest Coat", got[1].Name)
					assert.Equal(t, "Coat", got[199].Name)
				}).Return(analysis, tt.aiErr)
			if tt.wantErr {
				deps.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, "AI couldn't analyse your wardrobe right now. Try again in a moment.").Return(service.JobSnapshot{}, nil)
			} else {
				deps.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(in service.MarkJobCompletedInput) bool {
					return in.ID == jobID && string(in.Result) == `{"summary":"Solid basics.","missing_items":null,"strengths":null,"tips":null}`
				})).Return(nil)
			}

			err := svc.ProcessWardrobeAnalysisJob(t.Context(), jobID)
			assert.Equal(t, tt.wantErr, err != nil)
		})
	}
}

type wardrobeAnalysisDeps struct {
	items      *mocks.MockItemLister
	analyzer   *mocks.MockWardrobeAnalyzer
	jobs       *mocks.MockWardrobeAnalysisJobStore
	dispatcher *mocks.MockWardrobeAnalysisDispatcher
}

func newTestWardrobeAnalysisService(t *testing.T) (*service.WardrobeAnalysisService, wardrobeAnalysisDeps) {
	t.Helper()

	deps := wardrobeAnalysisDeps{
		items:      mocks.NewMockItemLister(t),
		analyzer:   mocks.NewMockWardrobeAnalyzer(t),
		jobs:       mocks.NewMockWardrobeAnalysisJobStore(t),
		dispatcher: mocks.NewMockWardrobeAnalysisDispatcher(t),
	}
	svc := service.NewWardrobeAnalysisService(service.WardrobeAnalysisServiceInput{
		Items:      deps.items,
		Analyzer:   deps.analyzer,
		Jobs:       deps.jobs,
		Dispatcher: deps.dispatcher,
	})
	return svc, deps
}
