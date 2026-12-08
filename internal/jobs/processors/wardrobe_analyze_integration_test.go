package processors_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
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
	enqueuer := jobprocessors.NewJobEnqueuer(store)
	ctx := testContext(t)
	userID := uuid.Must(uuid.NewV7())
	jobUUID := uuid.Must(uuid.NewV7())

	jobID, err := enqueuer.EnqueueWardrobeAnalyze(ctx, service.EnqueueWardrobeAnalyzeInput{UserID: userID, JobID: jobUUID})
	require.NoError(t, err)

	job := fetchStoredJob(t, ctx, pool, jobID)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(1), job.MaxAttempts)

	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.WardrobeAnalyzeJobKind, envelope.Kind)
	require.Equal(t, userID.String(), envelope.UserID)
	require.Equal(t, jobUUID.String(), envelope.Payload["job_id"])
}

func TestIntegrationWardrobeAnalyze_Process(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	itemStore := appstore.NewItemStore(queries)
	jobStore := appstore.NewItemUploadStore(queries)
	itemService := service.NewItemService(service.NewItemServiceInput{Logger: logger, Store: itemStore, Uploads: jobStore})
	svc := service.NewWardrobeAnalysisService(service.WardrobeAnalysisServiceInput{
		Items:    itemService,
		Analyzer: integrationWardrobeAnalyzer{},
		Jobs:     jobStore,
	})
	processor := &jobprocessors.WardrobeAnalyze{Svc: svc}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	_, err := itemStore.CreateItem(ctx, userID, service.CreateItemInput{Name: "Oxford Shirt", Category: "Tops"})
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

