package jobs_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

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

	pool := gothreadstest.NewDB(t)
	jobStore := store.NewItemUploadStore(db.New(pool))
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	cancel := store.NewAIJobCancellation(pool, queue)
	owner := createUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})

	started, cancelled := make(chan struct{}), make(chan error, 1)
	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return(nil, nil).Once()
	suggester := mocks.NewMockOutfitSuggester(t)
	suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool { return in.Brief == "Running" })).
		RunAndReturn(func(ctx context.Context, _ ai.SuggestOutfitInput) (ai.OutfitSuggestion, error) {
			close(started)
			<-ctx.Done()
			cancelled <- ctx.Err()
			return ai.OutfitSuggestion{}, ctx.Err()
		}).Once()
	outfits := service.NewOutfitService(slog.New(slog.DiscardHandler), nil, items, suggester, nil, jobStore, processors.NewJobEnqueuer(pool, queue))
	handler := jobs.NewJobHandler()
	handler.Register(service.OutfitSuggestJobKind, &processors.OutfitSuggest{Svc: outfits})
	client, err := jobs.NewWorkerClient(pool, handler, jobs.WorkerConfig{})
	require.NoError(t, err)

	queued, err := outfits.EnqueueSuggestOutfit(ctx, owner, service.SuggestOutfitRequest{Brief: "Queued"})
	require.NoError(t, err)
	require.NoError(t, cancel.CancelAIJob(ctx, service.CancelAIJobInput{ID: queued, UserID: owner, Kind: service.OutfitSuggestJobKind}))
	queuedJob, err := jobStore.GetJob(ctx, owner, queued)
	require.NoError(t, err)
	require.Equal(t, service.JobStatusCancelled, queuedJob.Status)
	queuedRiver, err := client.JobGet(ctx, queuedJob.RiverJobID)
	require.NoError(t, err)
	require.Equal(t, "cancelled", string(queuedRiver.State))

	running, err := outfits.EnqueueSuggestOutfit(ctx, owner, service.SuggestOutfitRequest{Brief: "Running"})
	require.NoError(t, err)
	withoutSignal, err := outfits.EnqueueSuggestOutfit(ctx, owner, service.SuggestOutfitRequest{Brief: "Cancelled without a River signal"})
	require.NoError(t, err)
	// Let the worker discover the durable cancellation without a River notification.
	withoutSignalRiverID, err := db.New(pool).CancelAIJob(ctx, db.CancelAIJobParams{ID: withoutSignal, UserID: owner, Kind: service.OutfitSuggestJobKind})
	require.NoError(t, err)
	require.NotNil(t, withoutSignalRiverID)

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

	require.NoError(t, cancel.CancelAIJob(ctx, service.CancelAIJobInput{ID: running, UserID: owner, Kind: service.OutfitSuggestJobKind}))
	select {
	case err := <-cancelled:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("River did not cancel the AI call")
	}
	runningJob, err := jobStore.GetJob(ctx, owner, running)
	require.NoError(t, err)
	for _, id := range []int64{runningJob.RiverJobID, *withoutSignalRiverID} {
		require.Eventually(t, func() bool {
			row, err := client.JobGet(ctx, id)
			return err == nil && string(row.State) == "cancelled"
		}, 5*time.Second, 25*time.Millisecond, "River job %d must be cancelled, not completed", id)
	}
	runningJob, err = jobStore.GetJob(ctx, owner, running)
	require.NoError(t, err)
	require.Equal(t, service.JobStatusCancelled, runningJob.Status)
	require.Empty(t, runningJob.Result)
	require.Empty(t, runningJob.ErrorMessage)
	queuedRiver, err = client.JobGet(ctx, queuedJob.RiverJobID)
	require.NoError(t, err)
	require.Zero(t, queuedRiver.Attempt, "the worker never started the queued job")
}
