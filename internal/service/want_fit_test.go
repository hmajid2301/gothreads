package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitWantFitService_Enqueue(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	wantID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		setup   func(deps wantFitDeps)
		wantErr error
	}{
		{
			name: "missing want is rejected",
			setup: func(deps wantFitDeps) {
				deps.wants.EXPECT().GetWant(mock.Anything, wantID).Return(service.Want{}, assert.AnError)
			},
			wantErr: assert.AnError,
		},
		{
			name: "empty wardrobe is rejected",
			setup: func(deps wantFitDeps) {
				deps.wants.EXPECT().GetWant(mock.Anything, wantID).Return(service.Want{Name: "Boots"}, nil)
				deps.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			},
			wantErr: service.ErrEmptyWardrobe,
		},
		{
			name: "enqueues a job and returns its id",
			setup: func(deps wantFitDeps) {
				deps.wants.EXPECT().GetWant(mock.Anything, wantID).Return(service.Want{Name: "Boots"}, nil)
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{{Name: "Tee"}}, nil)
				deps.dispatcher.EXPECT().EnqueueWantFit(mock.Anything, service.EnqueueWantFitInput{
					Job:    service.CreateJobInput{UserID: userID, Label: "How it fits", Payload: []byte(`{}`)},
					WantID: wantID,
				}).Return(service.JobSnapshot{ID: wantID, Status: service.JobStatusQueued}, nil)
			},
		},
		{
			name: "dispatch failure is returned",
			setup: func(deps wantFitDeps) {
				deps.wants.EXPECT().GetWant(mock.Anything, wantID).Return(service.Want{Name: "Boots"}, nil)
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{{Name: "Tee"}}, nil)
				deps.dispatcher.EXPECT().EnqueueWantFit(mock.Anything, mock.Anything).Return(service.JobSnapshot{}, assert.AnError)
			},
			wantErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestWantFitService(t)
			tt.setup(deps)

			_, err := svc.EnqueueWantFit(t.Context(), userID, wantID)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitWantFitService_Process(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	wantID := uuid.Must(uuid.NewV7())
	items := []service.Item{{Name: "Tee", Category: "Tops", Color: "White", Brand: "Uniqlo", WearCount: 3}}

	tests := []struct {
		name    string
		aiErr   error
		wantErr bool
	}{
		{name: "stores the fit line and completes the job"},
		{name: "ai failure marks the job failed", aiErr: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestWantFitService(t)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			deps.wants.EXPECT().GetWant(mock.Anything, wantID).Return(service.Want{Name: "Boots", Category: "Shoes"}, nil)
			deps.items.EXPECT().ListItems(mock.Anything).Return(items, nil)
			deps.analyzer.EXPECT().SuggestWantFit(mock.Anything, ai.WantFitItem{Name: "Boots", Category: "Shoes"}, mock.Anything).
				Return("Goes with your neutral tees", tt.aiErr)
			if tt.wantErr {
				deps.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, wantFitFailedMessage).Return(service.JobSnapshot{}, nil)
			} else {
				deps.wants.EXPECT().SetWantFitLine(mock.Anything, wantID, "Goes with your neutral tees").Return(nil)
				deps.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(in service.MarkJobCompletedInput) bool {
					return in.ID == jobID && in.ResourceType == "want" && in.ResourceID == wantID
				})).Return(nil)
			}

			err := svc.ProcessWantFitJob(t.Context(), jobID, wantID)
			assert.Equal(t, tt.wantErr, err != nil)
		})
	}
}

func TestUnitWantFitService_FitStatus(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())

	svc, deps := newTestWantFitService(t)
	deps.jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{Status: service.JobStatusCompleted}, nil)

	got, err := svc.FitStatus(t.Context(), userID, jobID)
	require.NoError(t, err)
	assert.Equal(t, service.JobStatusCompleted, got)
}

const wantFitFailedMessage = "AI couldn't work out how this fits right now. Try again in a moment."

type wantFitDeps struct {
	items      *mocks.MockItemLister
	analyzer   *mocks.MockWantFitAnalyzer
	wants      *mocks.MockWantFitStore
	jobs       *mocks.MockWantFitJobs
	dispatcher *mocks.MockWantFitDispatcher
}

func newTestWantFitService(t *testing.T) (*service.WantFitService, wantFitDeps) {
	t.Helper()

	deps := wantFitDeps{
		items:      mocks.NewMockItemLister(t),
		analyzer:   mocks.NewMockWantFitAnalyzer(t),
		wants:      mocks.NewMockWantFitStore(t),
		jobs:       mocks.NewMockWantFitJobs(t),
		dispatcher: mocks.NewMockWantFitDispatcher(t),
	}
	svc := service.NewWantFitService(service.WantFitServiceInput{
		Items:      deps.items,
		Analyzer:   deps.analyzer,
		Wants:      deps.wants,
		Jobs:       deps.jobs,
		Dispatcher: deps.dispatcher,
	})
	return svc, deps
}
