package service_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitBuyCheckEnqueue(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	want := buyCheckWant()

	tests := []struct {
		name    string
		want    service.Want
		setup   func(deps buyCheckDeps)
		wantErr error
	}{
		{
			name: "creates a job with want_id",
			want: want,
			setup: func(deps buyCheckDeps) {
				deps.jobs.EXPECT().ListBuyCheckJobs(mock.Anything, []uuid.UUID{want.ID}).Return(nil, nil)
				deps.dispatcher.EXPECT().EnqueueBuyCheck(mock.Anything, service.EnqueueBuyCheckInput{
					Job: service.CreateJobInput{
						UserID: userID, Label: want.Name,
						Payload: []byte(`{"want_id":"` + want.ID.String() + `"}`),
					},
					WantID: want.ID,
				}).Return(service.JobSnapshot{Status: service.JobStatusQueued}, nil)
			},
		},
		{
			name: "already running does nothing",
			want: want,
			setup: func(deps buyCheckDeps) {
				deps.jobs.EXPECT().ListBuyCheckJobs(mock.Anything, []uuid.UUID{want.ID}).Return([]service.BuyCheckJob{
					{WantID: want.ID, Job: service.JobSnapshot{Status: service.JobStatusProcessing, CreatedAt: time.Now()}},
				}, nil)
			},
		},
		{
			name:    "want without links",
			want:    service.Want{ID: want.ID, Kind: service.WantProduct, Name: "Idea"},
			setup:   func(buyCheckDeps) {},
			wantErr: service.ErrWantNoLink,
		},
		{
			name: "dispatch failure is returned",
			want: want,
			setup: func(deps buyCheckDeps) {
				deps.jobs.EXPECT().ListBuyCheckJobs(mock.Anything, mock.Anything).Return(nil, nil)
				deps.dispatcher.EXPECT().EnqueueBuyCheck(mock.Anything, mock.Anything).Return(service.JobSnapshot{}, assert.AnError)
			},
			wantErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestBuyCheckService(t)
			deps.wishlist.EXPECT().GetWant(mock.Anything, tt.want.ID).Return(tt.want, nil)
			tt.setup(deps)

			err := svc.Enqueue(t.Context(), userID, tt.want.ID)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitBuyCheckState(t *testing.T) {
	t.Parallel()

	want := buyCheckWant()
	result := service.BuyCheckResult{Verdict: service.BuyVerdictBuy, Checked: buyCheckSubject(want)}
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	t0 := time.Now().Add(-2 * time.Minute).UTC().Truncate(time.Second)
	completed := service.JobSnapshot{Status: service.JobStatusCompleted, Result: encoded, CreatedAt: t0, UpdatedAt: t0.Add(time.Minute)}
	jobID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name string
		rows []service.JobSnapshot
		want service.BuyCheckState
	}{
		{name: "nothing yet", want: service.BuyCheckState{}},
		{
			name: "completed only",
			rows: []service.JobSnapshot{completed},
			want: service.BuyCheckState{Latest: &result, LatestAt: completed.UpdatedAt},
		},
		{
			name: "completed and newer running",
			rows: []service.JobSnapshot{{ID: jobID, Status: service.JobStatusQueued, CreatedAt: t0.Add(time.Minute)}, completed},
			want: service.BuyCheckState{Latest: &result, LatestAt: completed.UpdatedAt, JobID: jobID, StartedAt: t0.Add(time.Minute), Running: true},
		},
		{
			name: "completed and newer failed",
			rows: []service.JobSnapshot{completed, {Status: service.JobStatusFailed, ErrorMessage: "AI down", CreatedAt: t0.Add(time.Minute)}},
			want: service.BuyCheckState{Latest: &result, LatestAt: completed.UpdatedAt, Failed: "AI down"},
		},
		{
			name: "older failed then completed",
			rows: []service.JobSnapshot{completed, {Status: service.JobStatusFailed, ErrorMessage: "AI down", CreatedAt: t0.Add(-time.Minute)}},
			want: service.BuyCheckState{Latest: &result, LatestAt: completed.UpdatedAt},
		},
		{
			name: "running started before completed finished",
			rows: []service.JobSnapshot{completed, {ID: jobID, Status: service.JobStatusProcessing, CreatedAt: t0.Add(30 * time.Second)}},
			want: service.BuyCheckState{Latest: &result, LatestAt: completed.UpdatedAt, JobID: jobID, StartedAt: t0.Add(30 * time.Second), Running: true},
		},
		{
			name: "unfinished row older than the cutoff counts as failed",
			rows: []service.JobSnapshot{{Status: service.JobStatusProcessing, CreatedAt: time.Now().Add(-time.Hour)}},
			want: service.BuyCheckState{Failed: "AI couldn't check this right now. Try again in a moment."},
		},
		{
			name: "failed only",
			rows: []service.JobSnapshot{{Status: service.JobStatusFailed, ErrorMessage: "AI down", CreatedAt: t0}},
			want: service.BuyCheckState{Failed: "AI down"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestBuyCheckService(t)
			rows := make([]service.BuyCheckJob, 0, len(tt.rows))
			for _, r := range tt.rows {
				rows = append(rows, service.BuyCheckJob{WantID: want.ID, Job: r})
			}
			deps.jobs.EXPECT().ListBuyCheckJobs(mock.Anything, []uuid.UUID{want.ID}).Return(rows, nil)

			got, err := svc.States(t.Context(), []service.Want{want})
			require.NoError(t, err)
			assert.Equal(t, tt.want, got[want.ID])
		})
	}
}

func TestUnitBuyCheckStale(t *testing.T) {
	t.Parallel()

	base := buyCheckWant()

	tests := []struct {
		name  string
		edit  func(w service.Want) service.Want
		stale bool
	}{
		{name: "same values", edit: func(w service.Want) service.Want { return w }},
		{name: "category changed", edit: func(w service.Want) service.Want { w.Category = "Knitwear"; return w }, stale: true},
		{name: "size changed", edit: func(w service.Want) service.Want {
			w.Size = &service.Size{System: service.SizeLetter, Value: "L"}
			return w
		}, stale: true},
		{name: "link url changed", edit: func(w service.Want) service.Want {
			w.Links = []service.WantLink{{ID: w.Links[0].ID, URL: "https://shop.example/other"}}
			return w
		}, stale: true},
		{name: "links removed", edit: func(w service.Want) service.Want { w.Links = nil; return w }, stale: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			encoded, err := json.Marshal(service.BuyCheckResult{Verdict: service.BuyVerdictMaybe, Checked: buyCheckSubject(base)})
			require.NoError(t, err)
			current := tt.edit(base)
			svc, deps := newTestBuyCheckService(t)
			deps.jobs.EXPECT().ListBuyCheckJobs(mock.Anything, mock.Anything).Return([]service.BuyCheckJob{
				{WantID: current.ID, Job: service.JobSnapshot{Status: service.JobStatusCompleted, Result: encoded}},
			}, nil)

			got, err := svc.States(t.Context(), []service.Want{current})
			require.NoError(t, err)
			assert.Equal(t, tt.stale, got[current.ID].Stale)
		})
	}
}

func TestUnitBuyCheckProcess(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	want := buyCheckWant()
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford", Category: "Tops", WearCount: 4}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms", WearCount: 9}
	sizes := service.SizesPage{MySizes: []service.MySize{{Category: "Tops", Size: service.Size{System: service.SizeLetter, Value: "M"}}}}

	tests := []struct {
		name           string
		raw            ai.PurchaseVerdict
		aiErr          error
		cancelCause    error
		wantErr        error
		wantMarkFailed bool
		check          func(t *testing.T, got service.BuyCheckResult)
	}{
		{
			name: "saves the sanitised result against the want",
			raw: ai.PurchaseVerdict{
				Verdict:   "BUY!",
				Reason:    "Fills a gap.",
				Size:      ai.PurchaseSize{Value: "M", Confidence: "high"},
				PairsWith: []string{jeans.ID.String(), uuid.Must(uuid.NewV7()).String()},
			},
			check: func(t *testing.T, got service.BuyCheckResult) {
				t.Helper()
				assert.Equal(t, service.BuyVerdictMaybe, got.Verdict)
				assert.Equal(t, []uuid.UUID{jeans.ID}, got.PairsWith)
				assert.Equal(t, service.SizeConfidenceLow, got.SizeConfidence)
				assert.Equal(t, buyCheckSubject(want), got.Checked)
			},
		},
		{name: "AI error marks the job failed", aiErr: assert.AnError, wantErr: assert.AnError, wantMarkFailed: true},
		{name: "timeout still marks the job failed", aiErr: context.DeadlineExceeded, wantErr: context.DeadlineExceeded, wantMarkFailed: true},
		{name: "River cancellation does not fail or complete the job", aiErr: context.Canceled, cancelCause: river.ErrJobCancelledRemotely},
		{name: "worker shutdown marks the job failed", aiErr: context.Canceled, cancelCause: assert.AnError, wantErr: context.Canceled, wantMarkFailed: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, deps := newTestBuyCheckService(t)
			deps.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			deps.wishlist.EXPECT().GetWant(mock.Anything, want.ID).Return(want, nil)
			deps.chart.EXPECT().FindSizeChart(mock.Anything, want.Links[0].URL).Return(service.ProductPage{}, "", nil)
			deps.wishlist.EXPECT().FillFromProduct(mock.Anything, want, service.ProductDetails{})
			deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{shirt, jeans}, nil)
			deps.sizes.EXPECT().Page(mock.Anything).Return(sizes, nil)
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			deps.ai.EXPECT().CheckPurchase(mock.Anything, mock.Anything).
				RunAndReturn(func(context.Context, ai.PurchaseInput) (ai.PurchaseVerdict, error) {
					if tt.cancelCause != nil {
						cancel(tt.cancelCause)
					}
					return tt.raw, tt.aiErr
				})

			if tt.wantMarkFailed {
				deps.jobs.EXPECT().MarkJobFailed(mock.MatchedBy(func(c context.Context) bool { return c.Err() == nil }), jobID, mock.Anything).
					Return(service.JobSnapshot{}, nil)
			}
			var saved service.MarkJobCompletedInput
			if tt.check != nil {
				deps.jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.Anything).
					RunAndReturn(func(_ context.Context, in service.MarkJobCompletedInput) error {
						saved = in
						return nil
					})
			}

			require.ErrorIs(t, svc.Process(ctx, jobID, want.ID), tt.wantErr)
			if tt.check != nil {
				assert.Equal(t, "want", saved.ResourceType)
				assert.Equal(t, want.ID, saved.ResourceID)
				var got service.BuyCheckResult
				require.NoError(t, json.Unmarshal(saved.Result, &got))
				tt.check(t, got)
			}
		})
	}
}

type buyCheckDeps struct {
	wishlist   *mocks.MockBuyCheckWishlist
	chart      *mocks.MockSizeChartFinder
	items      *mocks.MockItemLister
	sizes      *mocks.MockBuySizes
	ai         *mocks.MockPurchaseChecker
	jobs       *mocks.MockBuyCheckJobStore
	dispatcher *mocks.MockBuyCheckDispatcher
}

func newTestBuyCheckService(t *testing.T) (*service.BuyCheckService, buyCheckDeps) {
	t.Helper()

	deps := buyCheckDeps{
		wishlist:   mocks.NewMockBuyCheckWishlist(t),
		chart:      mocks.NewMockSizeChartFinder(t),
		items:      mocks.NewMockItemLister(t),
		sizes:      mocks.NewMockBuySizes(t),
		ai:         mocks.NewMockPurchaseChecker(t),
		jobs:       mocks.NewMockBuyCheckJobStore(t),
		dispatcher: mocks.NewMockBuyCheckDispatcher(t),
	}
	svc := service.NewBuyCheckService(service.BuyCheckServiceInput{
		Wishlist: deps.wishlist, Chart: deps.chart, Items: deps.items, Sizes: deps.sizes,
		AI: deps.ai, Jobs: deps.jobs, Dispatcher: deps.dispatcher,
	})
	return svc, deps
}

func buyCheckWant() service.Want {
	return service.Want{
		ID: uuid.Must(uuid.NewV7()), Kind: service.WantProduct, Name: "Linen shirt", Category: "Tops",
		Size:  &service.Size{System: service.SizeLetter, Value: "M"},
		Links: []service.WantLink{{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/shirt", Price: &service.Money{Minor: 4000, Currency: "GBP"}}},
	}
}

func buyCheckSubject(w service.Want) service.BuyCheckSubject {
	return service.BuyCheckSubject{LinkID: w.Links[0].ID, URL: w.Links[0].URL, Category: w.Category, Size: w.Size.Key()}
}
