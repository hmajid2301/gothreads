package processors_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationJobEnqueuer_EnqueueAnalyzeUpload(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, store)
	ctx, input := queueTestJob(t, pool)
	queued, err := enqueuer.EnqueueAnalyzeUpload(ctx, service.EnqueueAnalyzeUploadInput{
		Job:               input,
		SourceImageKey:    "items/source.png",
		SourceContentType: "image/png",
		KeepBackground:    true,
	})
	require.NoError(t, err)
	require.Positive(t, queued.RiverJobID)

	job := fetchStoredJob(t, ctx, pool, queued.RiverJobID)
	require.Equal(t, storequeue.JobKind, job.Kind)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(5), job.MaxAttempts)

	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.ItemAnalyzeUploadJobKind, envelope.Kind)
	require.Equal(t, input.UserID.String(), envelope.UserID)
	require.Equal(t, "items/source.png", envelope.DedupKey)
	require.Equal(t, queued.ID.String(), envelope.Payload["job_id"])
	require.Equal(t, "items/source.png", envelope.Payload["source_image_key"])
	require.Equal(t, "image/png", envelope.Payload["source_content_type"])
	require.Equal(t, true, envelope.Payload["keep_background"])
	require.NotContains(t, envelope.Payload, "user_id")
}

func TestIntegrationAnalyzeUpload_Process(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	itemUploadStore := appstore.NewItemUploadStore(queries)
	photoStorage := newIntegrationMemoryPhotoStorage()
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       logger,
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      itemUploadStore,
		Images: service.ItemImagePipeline{
			Storage:           photoStorage,
			BackgroundRemover: integrationBgRemover{},
		},
		AI: service.ItemAI{
			Analyzer: integrationImageDescriber{},
		},
	})
	processor := &jobprocessors.AnalyzeUpload{Svc: itemService}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	jobID := createProcessorJob(t, ctx, queries, userID, service.ItemAnalyzeUploadJobKind, "source.png")
	sourceImageKey := "items/source.png"
	require.NoError(t, photoStorage.UploadImage(ctx, userID, mustCreateProcessorTestPNG(t), sourceImageKey, "image/png"))

	args := mustJSON(t, jobpayloads.AnalyzeUploadJob{
		JobID:             jobID,
		SourceFilename:    "source.png",
		SourceImageKey:    sourceImageKey,
		SourceContentType: "image/png",
	})
	_, err := gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `ALTER TABLE jobs ADD CONSTRAINT reject_completion CHECK (status <> 'completed')`)
	require.NoError(t, err)
	require.Error(t, processor.Process(ctx, args))
	leaked, err := itemService.ListItems(ctx)
	require.NoError(t, err)
	require.Empty(t, leaked)
	_, err = gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `ALTER TABLE jobs DROP CONSTRAINT reject_completion`)
	require.NoError(t, err)
	require.NoError(t, processor.Process(ctx, args))
	require.NoError(t, processor.Process(ctx, args))

	items, err := itemService.ListItems(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Queued Shirt", items[0].Name)
	require.Equal(t, "Tops", items[0].Category)
	require.Equal(t, "TestBrand", items[0].Brand)
	require.Equal(t, "Blue", items[0].Color)
	require.Equal(t, "smart", items[0].Formality)
	require.Equal(t, "stripes", items[0].Pattern)
	require.NotEmpty(t, items[0].ImageURL)
	require.False(t, photoStorage.deleted(sourceImageKey), "only the cleaner deletes, and only keys it owns")

	job := fetchProcessorJob(t, ctx, pool, jobID)
	require.Equal(t, string(db.JobStatusCompleted), job.Status)
	require.JSONEq(t, mustJSONString(t, map[string]any{"created_item_id": items[0].ID.String()}), string(job.Result))
}

func TestIntegrationAnalyzeUpload_ProcessKeepBackground(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	photoStorage := newIntegrationMemoryPhotoStorage()
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       logger,
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      appstore.NewItemUploadStore(queries),
		Images: service.ItemImagePipeline{
			Storage:           photoStorage,
			BackgroundRemover: integrationBgRemover{},
		},
		AI: service.ItemAI{Analyzer: integrationImageDescriber{}},
	})
	processor := &jobprocessors.AnalyzeUpload{Svc: itemService}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	jobID := createProcessorJob(t, ctx, queries, userID, service.ItemAnalyzeUploadJobKind, "source.png")
	source := mustCreateProcessorTestPNG(t)
	require.NoError(t, photoStorage.UploadImage(ctx, userID, source, "items/source.png", "image/png"))

	require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.AnalyzeUploadJob{
		JobID:          jobID,
		SourceImageKey: "items/source.png",
		KeepBackground: true,
	})))

	items, err := itemService.ListItems(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	key, ok := strings.CutPrefix(items[0].ImageURL, "/images/")
	require.True(t, ok)
	data, _, err := photoStorage.GetImage(ctx, key)
	require.NoError(t, err)
	require.NotEqual(t, []byte("clean-png"), data)
}

func TestIntegrationAnalyzeUpload_ProcessInvalidPayload(t *testing.T) {
	t.Parallel()

	processor := &jobprocessors.AnalyzeUpload{Svc: &service.ItemService{}}

	err := processor.Process(t.Context(), json.RawMessage(`{"job_id":`))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to unmarshal analyze upload payload")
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
