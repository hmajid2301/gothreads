package processors_test

import (
	"encoding/json"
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

func TestIntegrationJobEnqueuer_EnqueueOutfitSuggest(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, store)
	ctx, input := queueTestJob(t, pool)
	keepID := uuid.Must(uuid.NewV7())
	queued, err := enqueuer.EnqueueOutfitSuggest(ctx, service.EnqueueOutfitSuggestInput{
		Job: input, Tags: []string{"casual"}, KeepItemIDs: []uuid.UUID{keepID}, Category: "Shoes",
	})
	require.NoError(t, err)
	require.Positive(t, queued.RiverJobID)

	job := fetchStoredJob(t, ctx, pool, queued.RiverJobID)
	require.Equal(t, storequeue.JobKind, job.Kind)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(3), job.MaxAttempts)

	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.OutfitSuggestJobKind, envelope.Kind)
	require.Equal(t, input.UserID.String(), envelope.UserID)
	require.Equal(t, queued.ID.String(), envelope.Payload["job_id"])
	require.Equal(t, []any{"casual"}, envelope.Payload["tags"])
	require.Equal(t, []any{keepID.String()}, envelope.Payload["keep_item_ids"])
	require.Equal(t, "Shoes", envelope.Payload["category"])
	require.NotContains(t, envelope.Payload, "user_id")
}

func TestIntegrationJobEnqueuer_EnqueueOutfitRate(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, store)
	ctx, input := queueTestJob(t, pool)
	item1 := uuid.Must(uuid.NewV7())
	item2 := uuid.Must(uuid.NewV7())

	queued, err := enqueuer.EnqueueOutfitRate(ctx, service.EnqueueOutfitRateInput{Job: input, ItemIDs: []uuid.UUID{item1, item2}})
	require.NoError(t, err)
	require.Positive(t, queued.RiverJobID)

	job := fetchStoredJob(t, ctx, pool, queued.RiverJobID)
	require.Equal(t, storequeue.JobKind, job.Kind)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(3), job.MaxAttempts)

	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.OutfitRateJobKind, envelope.Kind)
	require.Equal(t, input.UserID.String(), envelope.UserID)
	require.Equal(t, queued.ID.String(), envelope.Payload["job_id"])
	require.NotContains(t, envelope.Payload, "user_id")

	ids, ok := envelope.Payload["item_ids"].([]any)
	require.True(t, ok)
	require.Len(t, ids, 2)
	require.Contains(t, ids, item1.String())
	require.Contains(t, ids, item2.String())
}

func TestIntegrationOutfitRate_Process(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	itemUploadStore := appstore.NewItemUploadStore(queries)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       logger,
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      itemUploadStore,
	})
	outfitService := service.NewOutfitService(logger, queries, itemService, integrationOutfitSuggester{}, integrationOutfitRater{}, itemUploadStore, nil)
	processor := &jobprocessors.OutfitRate{Svc: outfitService}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

	item1, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Oxford Shirt", Category: "Tops"})
	require.NoError(t, err)
	item2, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Chinos", Category: "Bottoms"})
	require.NoError(t, err)

	jobID := createProcessorJob(t, ctx, queries, userID, service.OutfitRateJobKind, "rate")
	err = processor.Process(ctx, mustJSON(t, jobpayloads.OutfitRateJob{JobID: jobID, ItemIDs: []uuid.UUID{item1.ID, item2.ID}}))
	require.NoError(t, err)

	job := fetchProcessorJob(t, ctx, pool, jobID)
	require.Equal(t, string(db.JobStatusCompleted), job.Status)

	var result ai.OutfitRating
	require.NoError(t, json.Unmarshal(job.Result, &result))
	require.Equal(t, 8, result.Score)
	require.Equal(t, "Strong outfit", result.Feedback)
	require.Len(t, result.Strengths, 1)
	require.Contains(t, []string{"Oxford Shirt", "Chinos"}, result.Strengths[0])
	require.Equal(t, []string{"Add accessory"}, result.Improvements)
}

func TestIntegrationOutfitRate_ProcessInvalidPayload(t *testing.T) {
	t.Parallel()

	processor := &jobprocessors.OutfitRate{Svc: &service.OutfitService{}}

	err := processor.Process(t.Context(), json.RawMessage(`{"job_id":`))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to unmarshal outfit rate payload")
}
