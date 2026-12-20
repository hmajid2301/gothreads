package processors_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationJobEnqueuer_EnqueueWardrobeAnalyze(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, store)
	ctx, input := queueTestJob(t, pool)
	queued, err := enqueuer.EnqueueWardrobeAnalyze(ctx, service.EnqueueWardrobeAnalyzeInput{Job: input})
	require.NoError(t, err)

	job := fetchStoredJob(t, ctx, pool, queued.RiverJobID)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(1), job.MaxAttempts)

	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.WardrobeAnalyzeJobKind, envelope.Kind)
	require.Equal(t, input.UserID.String(), envelope.UserID)
	require.Equal(t, queued.ID.String(), envelope.Payload["job_id"])
}

func TestIntegrationJobDispatchAtomic(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	jobs := appstore.NewItemUploadStore(db.New(pool))
	items := gothreadstest.NewItemService(pool)
	_, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	svc := service.NewWardrobeAnalysisService(service.WardrobeAnalysisServiceInput{
		Items: items, Jobs: jobs, Dispatcher: jobprocessors.NewJobEnqueuer(pool, queue),
	})
	_, err = gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `ALTER TABLE river_job ADD CONSTRAINT reject_ai_queue CHECK (queue <> 'ai')`)
	require.NoError(t, err)
	require.Error(t, svc.EnqueueWardrobeAnalysis(ctx, userID))
	appJobs, err := jobs.ListRecentJobsByKind(ctx, userID, service.WardrobeAnalyzeJobKind, 10)
	require.NoError(t, err)
	require.Empty(t, appJobs)
	var riverCount int
	require.NoError(t, gothreadstest.OwnerPool(t, pool).QueryRow(t.Context(), `SELECT count(*) FROM river_job`).Scan(&riverCount))
	require.Zero(t, riverCount)

	_, err = gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `ALTER TABLE river_job DROP CONSTRAINT reject_ai_queue`)
	require.NoError(t, err)
	require.NoError(t, svc.EnqueueWardrobeAnalysis(ctx, userID))
	appJobs, err = jobs.ListRecentJobsByKind(ctx, userID, service.WardrobeAnalyzeJobKind, 10)
	require.NoError(t, err)
	require.Len(t, appJobs, 1)
	require.Equal(t, service.JobStatusQueued, appJobs[0].Status)
	job := fetchStoredJob(t, ctx, pool, appJobs[0].RiverJobID)
	require.Equal(t, appJobs[0].ID.String(), decodeEnvelope(t, job.Args).Payload["job_id"])
	require.NoError(t, jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: appJobs[0].ID, Result: []byte(`{}`)}))
	late, err := jobs.SetJobQueued(ctx, appJobs[0].ID, job.ID)
	require.NoError(t, err)
	require.Equal(t, service.JobStatusCompleted, late.Status)
}

func TestIntegrationWardrobeAnalyze_Process(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	jobStore := appstore.NewItemUploadStore(queries)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       logger,
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      jobStore,
	})
	svc := service.NewWardrobeAnalysisService(service.WardrobeAnalysisServiceInput{
		Items:    itemService,
		Analyzer: integrationWardrobeAnalyzer{},
		Jobs:     jobStore,
	})
	processor := &jobprocessors.WardrobeAnalyze{Svc: svc}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	_, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Oxford Shirt", Category: "Tops"})
	require.NoError(t, err)

	jobID := createProcessorJob(t, ctx, queries, userID, service.WardrobeAnalyzeJobKind, "analyze")
	require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.WardrobeAnalyzeJob{JobID: jobID})))

	state, err := svc.LatestWardrobeAnalysis(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, service.WardrobeAnalysisDone, state.Status)
	require.Equal(t, "1 items: Oxford Shirt", state.Result.Summary)
}

type integrationWardrobeAnalyzer struct{}

func (integrationWardrobeAnalyzer) AnalyzeWardrobe(_ context.Context, items []ai.WardrobeItem) (ai.WardrobeAnalysis, error) {
	return ai.WardrobeAnalysis{Summary: fmt.Sprintf("%d items: %s", len(items), items[0].Name)}, nil
}
