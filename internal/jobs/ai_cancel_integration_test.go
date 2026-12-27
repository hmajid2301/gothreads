package jobs_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobs"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationWorkerCancelsAIJob(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		kind  string
		setup func(*testing.T, *aiCancelWorkerFixture) service.CancelAIJobInput
	}{
		{service.OutfitSuggestJobKind, setupSuggestCancellation},
		{service.OutfitRateJobKind, setupRatingCancellation},
		{service.BuyCheckJobKind, setupBuyCheckCancellation},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			queue, err := storequeue.New(pool)
			require.NoError(t, err)
			owner := createUser(t, pool)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			started, cancelled := make(chan struct{}), make(chan error, 1)
			f := aiCancelWorkerFixture{
				ctx: ctx, owner: owner, queries: db.New(pool), items: gothreadstest.NewItemService(pool),
				jobs: store.NewItemUploadStore(db.New(pool)), queue: store.NewAIJobCancellation(pool, queue),
				handler: jobs.NewJobHandler(), dispatcher: processors.NewJobEnqueuer(pool, queue),
				blockAI: func(ctx context.Context) error {
					close(started)
					<-ctx.Done()
					cancelled <- context.Cause(ctx)
					return ctx.Err()
				},
			}
			input := tc.setup(t, &f)
			client, err := jobs.NewWorkerClient(pool, f.handler, jobs.WorkerConfig{})
			require.NoError(t, err)
			require.NoError(t, client.Start(t.Context()))
			t.Cleanup(func() {
				stopCtx, stop := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
				defer stop()
				require.NoError(t, client.StopAndCancel(stopCtx))
			})
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("worker never reached the AI call")
			}

			require.NoError(t, f.queue.CancelAIJob(ctx, input))
			select {
			case cause := <-cancelled:
				require.ErrorIs(t, cause, river.ErrJobCancelledRemotely)
			case <-time.After(5 * time.Second):
				t.Fatal("River did not cancel the AI call")
			}
			running, err := f.jobs.GetJob(ctx, owner, input.ID)
			require.NoError(t, err)
			ids := []int64{running.RiverJobID}
			if f.withoutSignal != 0 {
				ids = append(ids, f.withoutSignal)
			}
			for _, id := range ids {
				require.Eventually(t, func() bool {
					row, err := client.JobGet(ctx, id)
					return err == nil && row.State == "cancelled"
				}, 5*time.Second, 25*time.Millisecond, "River job %d must be cancelled, not completed", id)
			}
			if f.queued != 0 {
				row, err := client.JobGet(ctx, f.queued)
				require.NoError(t, err)
				require.EqualValues(t, "cancelled", row.State)
				require.Zero(t, row.Attempt, "the worker never started the queued job")
			}
			running, err = f.jobs.GetJob(ctx, owner, input.ID)
			require.NoError(t, err)
			require.Equal(t, service.JobStatusCancelled, running.Status)
			require.Empty(t, running.Result)
			require.Empty(t, running.ErrorMessage)
		})
	}
}

type aiCancelWorkerFixture struct {
	ctx                   context.Context
	owner                 uuid.UUID
	queries               *db.Queries
	items                 *service.ItemService
	jobs                  *store.ItemUploadStore
	queue                 *store.AIJobCancellation
	handler               *jobs.JobHandler
	dispatcher            *processors.JobEnqueuer
	blockAI               func(context.Context) error
	queued, withoutSignal int64
}

func setupSuggestCancellation(t *testing.T, f *aiCancelWorkerFixture) service.CancelAIJobInput {
	t.Helper()
	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return(nil, nil).Once()
	suggester := mocks.NewMockOutfitSuggester(t)
	suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool { return in.Brief == "Running" })).
		RunAndReturn(func(ctx context.Context, _ ai.SuggestOutfitInput) (ai.OutfitSuggestion, error) {
			return ai.OutfitSuggestion{}, f.blockAI(ctx)
		}).Once()
	outfits := service.NewOutfitService(slog.New(slog.DiscardHandler), nil, items, suggester, nil, f.jobs, f.dispatcher)
	f.handler.Register(service.OutfitSuggestJobKind, &processors.OutfitSuggest{Svc: outfits})

	queued, err := outfits.EnqueueSuggestOutfit(f.ctx, f.owner, service.SuggestOutfitRequest{Brief: "Queued"})
	require.NoError(t, err)
	require.NoError(t, f.queue.CancelAIJob(f.ctx, service.CancelAIJobInput{ID: queued, UserID: f.owner, Kind: service.OutfitSuggestJobKind}))
	queuedJob, err := f.jobs.GetJob(f.ctx, f.owner, queued)
	require.NoError(t, err)
	require.Equal(t, service.JobStatusCancelled, queuedJob.Status)
	f.queued = queuedJob.RiverJobID

	withoutSignal, err := outfits.EnqueueSuggestOutfit(f.ctx, f.owner, service.SuggestOutfitRequest{Brief: "Cancelled without a River signal"})
	require.NoError(t, err)
	withoutSignalRiverID, err := f.queries.CancelAIJob(f.ctx, db.CancelAIJobParams{ID: withoutSignal, UserID: f.owner, Kind: service.OutfitSuggestJobKind})
	require.NoError(t, err)
	require.NotNil(t, withoutSignalRiverID)
	f.withoutSignal = *withoutSignalRiverID

	running, err := outfits.EnqueueSuggestOutfit(f.ctx, f.owner, service.SuggestOutfitRequest{Brief: "Running"})
	require.NoError(t, err)
	return service.CancelAIJobInput{ID: running, UserID: f.owner, Kind: service.OutfitSuggestJobKind}
}

func setupRatingCancellation(t *testing.T, f *aiCancelWorkerFixture) service.CancelAIJobInput {
	t.Helper()
	rater := mocks.NewMockOutfitRater(t)
	rater.EXPECT().RateOutfit(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, _ ai.RateOutfitInput) (ai.OutfitRating, error) {
			return ai.OutfitRating{}, f.blockAI(ctx)
		}).Once()
	outfits := service.NewOutfitService(slog.New(slog.DiscardHandler), f.queries, f.items, nil, rater, f.jobs, f.dispatcher)
	f.handler.Register(service.OutfitRateJobKind, &processors.OutfitRate{Svc: outfits})
	item, err := f.items.CreateItem(f.ctx, f.owner, service.CreateItemInput{Name: "Oxford shirt", Category: "Tops"})
	require.NoError(t, err)
	outfit, err := outfits.CreateDraft(f.ctx, f.owner, service.CreateOutfitInput{ItemIDs: []uuid.UUID{item.ID}})
	require.NoError(t, err)

	id, err := outfits.EnqueueRateOutfit(f.ctx, service.RateOutfitRequest{UserID: f.owner, OutfitID: outfit.ID, ItemIDs: []uuid.UUID{item.ID}})
	require.NoError(t, err)
	return service.CancelAIJobInput{ID: id, UserID: f.owner, ResourceID: outfit.ID, Kind: service.OutfitRateJobKind}
}

func setupBuyCheckCancellation(t *testing.T, f *aiCancelWorkerFixture) service.CancelAIJobInput {
	t.Helper()
	const url = "https://shop.example/oxford-shirt"
	want := service.Want{ID: uuid.Must(uuid.NewV7()), Name: "Oxford shirt", Category: "Tops", Links: []service.WantLink{{URL: url}}}
	wishlist := mocks.NewMockBuyCheckWishlist(t)
	wishlist.EXPECT().GetWant(mock.Anything, want.ID).Return(want, nil)
	wishlist.EXPECT().FillFromProduct(mock.Anything, want, service.ProductDetails{}).Once()
	chart := mocks.NewMockSizeChartFinder(t)
	chart.EXPECT().FindSizeChart(mock.Anything, url).Return(service.ProductPage{}, "", nil).Once()
	sizes := mocks.NewMockBuySizes(t)
	sizes.EXPECT().Page(mock.Anything).Return(service.SizesPage{}, nil).Once()
	checker := mocks.NewMockPurchaseChecker(t)
	checker.EXPECT().CheckPurchase(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, _ ai.PurchaseInput) (ai.PurchaseVerdict, error) {
			return ai.PurchaseVerdict{}, f.blockAI(ctx)
		}).Once()
	buy := service.NewBuyCheckService(service.BuyCheckServiceInput{Wishlist: wishlist, Chart: chart, Items: f.items, Sizes: sizes, AI: checker, Jobs: f.jobs, Dispatcher: f.dispatcher})
	f.handler.Register(service.BuyCheckJobKind, &processors.BuyCheck{Svc: buy})

	require.NoError(t, buy.Enqueue(f.ctx, f.owner, want.ID))
	rows, err := f.jobs.ListBuyCheckJobs(f.ctx, []uuid.UUID{want.ID})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	return service.CancelAIJobInput{ID: rows[0].Job.ID, UserID: f.owner, ResourceID: want.ID, Kind: service.BuyCheckJobKind}
}
