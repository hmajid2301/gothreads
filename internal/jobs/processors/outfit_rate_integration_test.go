package processors_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
	"gothreads/internal/transport/http/auth"
)

func TestIntegrationItemJobEnqueuer_EnqueueOutfitSuggest(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewItemJobEnqueuer(store)
	ctx := testContext(t)
	userID := uuid.Must(uuid.NewV7())

	jobUUID := uuid.Must(uuid.NewV7())

	jobID, err := enqueuer.EnqueueOutfitSuggest(ctx, service.EnqueueOutfitSuggestInput{
		UserID:   userID,
		JobID:    jobUUID,
		Occasion: "Casual",
	})
	require.NoError(t, err)
	require.Positive(t, jobID)

	job := fetchStoredJob(t, ctx, pool, jobID)
	require.Equal(t, storequeue.JobKind, job.Kind)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(3), job.MaxAttempts)

	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.OutfitSuggestJobKind, envelope.Kind)
	require.Equal(t, userID.String(), envelope.UserID)
	require.Equal(t, jobUUID.String(), envelope.Payload["job_id"])
	require.Equal(t, "Casual", envelope.Payload["occasion"])
	require.NotContains(t, envelope.Payload, "user_id")
}

func TestIntegrationItemJobEnqueuer_EnqueueOutfitRate(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewItemJobEnqueuer(store)
	ctx := testContext(t)
	userID := uuid.Must(uuid.NewV7())

	jobUUID := uuid.Must(uuid.NewV7())
	item1 := uuid.Must(uuid.NewV7())
	item2 := uuid.Must(uuid.NewV7())

	jobID, err := enqueuer.EnqueueOutfitRate(ctx, service.EnqueueOutfitRateInput{
		UserID:  userID,
		JobID:   jobUUID,
		ItemIDs: []uuid.UUID{item1, item2},
	})
	require.NoError(t, err)
	require.Positive(t, jobID)

	job := fetchStoredJob(t, ctx, pool, jobID)
	require.Equal(t, storequeue.JobKind, job.Kind)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(3), job.MaxAttempts)

	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.OutfitRateJobKind, envelope.Kind)
	require.Equal(t, userID.String(), envelope.UserID)
	require.Equal(t, jobUUID.String(), envelope.Payload["job_id"])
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
	itemStore := appstore.NewItemStore(queries)
	outfitService := service.NewOutfitService(logger, queries, itemStore, integrationOutfitSuggester{}, integrationOutfitRater{}, queries, nil)
	processor := &jobprocessors.OutfitRate{Svc: outfitService}

	userID := createProcessorUser(t, pool)
	ctx := auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true})

	item1, err := itemStore.CreateItem(ctx, db.CreateItemParams{UserID: userID, Name: "Oxford Shirt", Category: "Tops", ImageUrl: pgtype.Text{}})
	require.NoError(t, err)
	item2, err := itemStore.CreateItem(ctx, db.CreateItemParams{UserID: userID, Name: "Chinos", Category: "Bottoms", ImageUrl: pgtype.Text{}})
	require.NoError(t, err)

	jobID := createProcessorJob(t, ctx, queries, userID, service.OutfitRateJobKind, "rate")
	err = processor.Process(ctx, mustJSON(t, service.OutfitRatePayload{JobID: jobID, ItemIDs: []uuid.UUID{item1.ID, item2.ID}}))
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
