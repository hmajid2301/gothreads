package processors_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
	"gothreads/internal/transport/http/auth"
)

func TestIntegrationItemJobEnqueuer_EnqueueAnalyzeUpload(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewItemJobEnqueuer(store)
	ctx := testContext(t)
	userID := uuid.Must(uuid.NewV7())

	itemUploadID := uuid.Must(uuid.NewV7())

	jobID, err := enqueuer.EnqueueAnalyzeUpload(ctx, service.EnqueueAnalyzeUploadInput{
		UserID:            userID,
		JobID:             itemUploadID,
		SourceImageKey:    "items/source.png",
		SourceContentType: "image/png",
	})
	require.NoError(t, err)
	require.Positive(t, jobID)

	job := fetchStoredJob(t, ctx, pool, jobID)
	require.Equal(t, storequeue.JobKind, job.Kind)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(5), job.MaxAttempts)

	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.ItemAnalyzeUploadJobKind, envelope.Kind)
	require.Equal(t, userID.String(), envelope.UserID)
	require.Equal(t, "items/source.png", envelope.DedupKey)
	require.Equal(t, itemUploadID.String(), envelope.Payload["job_id"])
	require.Equal(t, "items/source.png", envelope.Payload["source_image_key"])
	require.Equal(t, "image/png", envelope.Payload["source_content_type"])
	require.NotContains(t, envelope.Payload, "user_id")
}

func TestIntegrationAnalyzeUpload_Process(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	itemStore := appstore.NewItemStore(queries)
	photoStorage := newIntegrationMemoryPhotoStorage()
	itemService := service.NewItemService(logger, itemStore, itemStore, photoStorage, integrationBgRemover{}, integrationImageDescriber{}, nil, nil)
	processor := &jobprocessors.AnalyzeUpload{Svc: itemService}

	userID := createProcessorUser(t, pool)
	ctx := auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true})
	jobID := createProcessorJob(t, ctx, queries, userID, service.ItemAnalyzeUploadJobKind, "source.png")
	sourceImageKey := "items/source.png"
	require.NoError(t, photoStorage.UploadImage(ctx, userID, mustCreateProcessorTestPNG(t), sourceImageKey, "image/png"))

	err := processor.Process(ctx, mustJSON(t, service.AnalyzeUploadPayload{
		JobID:             jobID,
		SourceFilename:    "source.png",
		SourceImageKey:    sourceImageKey,
		SourceContentType: "image/png",
	}))
	require.NoError(t, err)

	items, err := itemStore.ListItems(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Queued Shirt", items[0].Name)
	require.Equal(t, "Tops", items[0].Category)
	require.Equal(t, "TestBrand", items[0].Brand.String)
	require.Equal(t, "Blue", items[0].Color.String)
	require.True(t, items[0].ImageUrl.Valid)
	require.True(t, photoStorage.deleted(sourceImageKey))

	job := fetchProcessorJob(t, ctx, pool, jobID)
	require.Equal(t, string(db.JobStatusCompleted), job.Status)
	require.JSONEq(t, mustJSONString(t, map[string]any{"created_item_id": items[0].ID.String()}), string(job.Result))
}

func TestIntegrationAnalyzeUpload_ProcessInvalidPayload(t *testing.T) {
	t.Parallel()

	processor := &jobprocessors.AnalyzeUpload{Svc: &service.ItemService{}}

	err := processor.Process(t.Context(), json.RawMessage(`{"job_id":`))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to unmarshal analyze upload payload")
}

func testContext(t *testing.T) context.Context {
	t.Helper()

	userID, err := uuid.NewV7()
	require.NoError(t, err)

	return auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true})
}

func fetchStoredJob(t *testing.T, ctx context.Context, pool *pgxpool.Pool, jobID int64) storedJob {
	t.Helper()

	var job storedJob
	err := pool.QueryRow(ctx, `
		SELECT id, kind, queue, max_attempts, args
		FROM river_job
		WHERE id = $1
	`, jobID).Scan(&job.ID, &job.Kind, &job.Queue, &job.MaxAttempts, &job.Args)
	require.NoError(t, err)

	return job
}

type storedJob struct {
	ID          int64
	Kind        string
	Queue       string
	MaxAttempts int16
	Args        []byte
}

type storedEnvelope struct {
	Kind     string         `json:"kind"`
	Payload  map[string]any `json:"payload"`
	UserID   string         `json:"user_id"`
	DedupKey string         `json:"dedup_key"`
}

func decodeEnvelope(t *testing.T, args []byte) storedEnvelope {
	t.Helper()

	var envelope storedEnvelope
	require.NoError(t, json.Unmarshal(args, &envelope))
	return envelope
}

func mustJSONString(t *testing.T, v any) string {
	t.Helper()

	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}
