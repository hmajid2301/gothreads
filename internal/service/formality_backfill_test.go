package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitFormalityBackfillService_Enqueue(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		setup   func(deps formalityBackfillDeps)
		wantErr error
	}{
		{
			name: "no-op while running",
			setup: func(deps formalityBackfillDeps) {
				deps.expectLatest(userID, []service.JobSnapshot{{Status: service.JobStatusProcessing}})
			},
		},
		{
			name: "nothing to backfill",
			setup: func(deps formalityBackfillDeps) {
				deps.expectLatest(userID, nil)
				deps.items.EXPECT().CountItemsMissingFormality(mock.Anything).Return(0, nil)
			},
			wantErr: service.ErrNothingToBackfill,
		},
		{
			name: "queues an empty payload after a finished run",
			setup: func(deps formalityBackfillDeps) {
				deps.expectLatest(userID, []service.JobSnapshot{{Status: service.JobStatusCompleted}})
				deps.items.EXPECT().CountItemsMissingFormality(mock.Anything).Return(4, nil)
				deps.dispatcher.EXPECT().EnqueueFormalityBackfill(mock.Anything, service.EnqueueFormalityBackfillInput{
					Job: service.CreateJobInput{UserID: userID, Label: "formality", Payload: []byte(`{}`)},
				}).Return(service.JobSnapshot{Status: service.JobStatusQueued}, nil)
			},
		},
		{
			name: "dispatch failure",
			setup: func(deps formalityBackfillDeps) {
				deps.expectLatest(userID, []service.JobSnapshot{{Status: service.JobStatusFailed}})
				deps.items.EXPECT().CountItemsMissingFormality(mock.Anything).Return(4, nil)
				deps.dispatcher.EXPECT().EnqueueFormalityBackfill(mock.Anything, mock.Anything).Return(service.JobSnapshot{}, assert.AnError)
			},
			wantErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestFormalityBackfillService(t)
			tt.setup(deps)

			err := svc.Enqueue(t.Context(), userID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitFormalityBackfillService_Process(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	items := make([]service.Item, 85)
	for i := range items {
		items[i] = service.Item{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Tee %d", i), Category: "Tops"}
	}

	tests := []struct {
		name      string
		failBatch map[int]bool
		wantErr   bool
		wantCount int
	}{
		{name: "runs 85 items in 3 batches", wantCount: 85},
		{name: "a failed batch is skipped", failBatch: map[int]bool{1: true}, wantCount: 45},
		{name: "every batch failing fails the job", failBatch: map[int]bool{0: true, 1: true, 2: true}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestFormalityBackfillService(t)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			deps.items.EXPECT().ListItemsMissingFormality(mock.Anything, service.MaxFormalityBackfillItems).Return(items, nil)
			batch := 0
			sizes := []int{}
			deps.suggester.EXPECT().SuggestFormality(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, in []ai.FormalityItem) (map[string]string, error) {
					defer func() { batch++ }()
					sizes = append(sizes, len(in))
					if tt.failBatch[batch] {
						return nil, assert.AnError
					}
					out := map[string]string{}
					for i, item := range in {
						if i%2 == 0 {
							out[item.ID] = "casual"
						}
					}
					return out, nil
				}).Times(3)
			if tt.wantErr {
				deps.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, "AI couldn't suggest formality right now. Try again in a moment.").Return(service.JobSnapshot{}, nil)
			} else {
				deps.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(in service.MarkJobCompletedInput) bool {
					var result struct {
						Suggestions []service.FormalitySuggestion `json:"suggestions"`
					}
					require.NoError(t, json.Unmarshal(in.Result, &result))
					assert.Len(t, result.Suggestions, tt.wantCount)
					assert.Equal(t, "casual", result.Suggestions[0].Formality)
					assert.Empty(t, result.Suggestions[1].Formality)
					return in.ID == jobID
				})).Return(nil)
			}

			err := svc.Process(t.Context(), jobID)

			assert.Equal(t, tt.wantErr, err != nil)
			assert.Equal(t, []int{40, 40, 5}, sizes)
		})
	}
}

func TestUnitFormalityBackfillService_Latest(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	kept, set := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	result, err := json.Marshal(map[string]any{"suggestions": []service.FormalitySuggestion{
		{ItemID: kept, Formality: "smart"},
		{ItemID: set, Formality: "casual"},
	}})
	require.NoError(t, err)

	tests := []struct {
		name    string
		rows    []service.JobSnapshot
		pending []service.Item
		want    service.FormalityBackfillState
	}{
		{name: "never run", want: service.FormalityBackfillState{}},
		{name: "queued is running", rows: []service.JobSnapshot{{Status: service.JobStatusQueued}}, want: service.FormalityBackfillState{Status: service.FormalityBackfillRunning}},
		{name: "failed", rows: []service.JobSnapshot{{Status: service.JobStatusFailed, ErrorMessage: "AI is down"}}, want: service.FormalityBackfillState{Status: service.FormalityBackfillFailed, Message: "AI is down"}},
		{
			name: "decodes and drops rows that are no longer pending", rows: []service.JobSnapshot{{Status: service.JobStatusCompleted, Result: result}},
			pending: []service.Item{{ID: kept}},
			want:    service.FormalityBackfillState{Status: service.FormalityBackfillDone, Suggestions: []service.FormalitySuggestion{{ItemID: kept, Formality: "smart"}}},
		},
		{
			name: "done with no rows left is none", rows: []service.JobSnapshot{{Status: service.JobStatusCompleted, Result: result}},
			want: service.FormalityBackfillState{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestFormalityBackfillService(t)
			deps.expectLatest(userID, tt.rows)
			if len(tt.rows) > 0 && tt.rows[0].Status == service.JobStatusCompleted {
				deps.items.EXPECT().ListPendingFormalityItems(mock.Anything, []uuid.UUID{kept, set}).Return(tt.pending, nil)
			}

			got, err := svc.Latest(t.Context(), userID)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitFormalityBackfillService_Accept(t *testing.T) {
	t.Parallel()

	a, b, c := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		choices []service.FormalitySuggestion
		stored  []service.FormalitySuggestion
		set     int
		wantErr error
	}{
		{
			name:    "reviews every choice, none included",
			choices: []service.FormalitySuggestion{{ItemID: a, Formality: "Smart"}, {ItemID: b}, {ItemID: c, Formality: "casual"}},
			stored:  []service.FormalitySuggestion{{ItemID: a, Formality: "smart"}, {ItemID: b}, {ItemID: c, Formality: "casual"}},
			set:     1,
		},
		{name: "invalid value", choices: []service.FormalitySuggestion{{ItemID: a, Formality: "gym"}}, wantErr: service.ErrInvalidFormality},
		{name: "no choices", wantErr: service.ErrInvalidFormality},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestFormalityBackfillService(t)
			if tt.stored != nil {
				deps.items.EXPECT().ReviewItemFormality(mock.Anything, tt.stored).Return(tt.set, nil)
			}

			got, err := svc.Accept(t.Context(), service.AcceptFormalityInput{Choices: tt.choices})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.set, got)
		})
	}
}

func TestUnitFormalityBackfillService_Review(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	pending, archived := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	result, err := json.Marshal(map[string]any{"suggestions": []service.FormalitySuggestion{
		{ItemID: pending, Formality: "smart"},
		{ItemID: archived},
	}})
	require.NoError(t, err)

	svc, deps := newTestFormalityBackfillService(t)
	deps.expectLatest(userID, []service.JobSnapshot{{Status: service.JobStatusCompleted, Result: result}})
	deps.items.EXPECT().ListPendingFormalityItems(mock.Anything, []uuid.UUID{pending, archived}).Return([]service.Item{{ID: pending, Name: "Suit"}}, nil)
	deps.items.EXPECT().CountItemsMissingFormality(mock.Anything).Return(7, nil)

	got, err := svc.Review(t.Context(), userID)

	require.NoError(t, err)
	assert.Equal(t, 7, got.Missing)
	assert.Equal(t, []service.FormalityReviewRow{{Item: service.Item{ID: pending, Name: "Suit"}, Suggested: "smart"}}, got.Rows)
}

type formalityBackfillDeps struct {
	items      *mocks.MockFormalityBackfillStore
	suggester  *mocks.MockFormalitySuggester
	jobs       *mocks.MockFormalityBackfillJobStore
	dispatcher *mocks.MockFormalityBackfillDispatcher
}

func (d formalityBackfillDeps) expectLatest(userID uuid.UUID, rows []service.JobSnapshot) {
	d.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.FormalityBackfillJobKind, int32(1)).Return(rows, nil)
}

func newTestFormalityBackfillService(t *testing.T) (*service.FormalityBackfillService, formalityBackfillDeps) {
	t.Helper()

	deps := formalityBackfillDeps{
		items:      mocks.NewMockFormalityBackfillStore(t),
		suggester:  mocks.NewMockFormalitySuggester(t),
		jobs:       mocks.NewMockFormalityBackfillJobStore(t),
		dispatcher: mocks.NewMockFormalityBackfillDispatcher(t),
	}
	svc := service.NewFormalityBackfillService(service.FormalityBackfillServiceInput{
		Logger:     slog.New(slog.DiscardHandler),
		Items:      deps.items,
		Suggester:  deps.suggester,
		Jobs:       deps.jobs,
		Dispatcher: deps.dispatcher,
	})
	return svc, deps
}
