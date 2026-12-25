package jobs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationWorker_ProcessAnalyzeUpload(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{}))
	queries := db.New(pool)
	itemUploadStore := appstore.NewItemUploadStore(queries)
	photoStorage := newMemoryPhotoStorage()
	queueStore, err := storequeue.New(pool)
	require.NoError(t, err)
	handler := jobs.NewJobHandler()
	itemJobEnqueuer := jobprocessors.NewJobEnqueuer(pool, queueStore)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       logger,
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      itemUploadStore,
		Images: service.ItemImagePipeline{
			Storage:           photoStorage,
			BackgroundRemover: fakeBgRemover{},
		},
		AI: service.ItemAI{
			Analyzer: fakeImageDescriber{},
		},
		Jobs: itemJobEnqueuer,
	})
	handler.Register(service.ItemAnalyzeUploadJobKind, &jobprocessors.AnalyzeUpload{Svc: itemService})

	workerClient, err := jobs.NewWorkerClient(pool, handler, jobs.WorkerConfig{})
	require.NoError(t, err)

	userID := createUser(t, pool)
	authCtx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	batchID := uuid.Must(uuid.NewV7())
	jobPayload, err := json.Marshal(map[string]any{
		"batch_id":            batchID.String(),
		"source_filename":     "source.png",
		"source_image_key":    "",
		"source_content_type": "",
	})
	require.NoError(t, err)
	sourceImageKey := "items/source.png"
	require.NoError(t, photoStorage.UploadImage(authCtx, userID, mustCreateTestPNG(t), sourceImageKey, "image/png"))

	workerCtx, cancel := context.WithCancel(t.Context())
	defer cancel()

	workerErrCh := make(chan error, 1)
	go func() {
		workerErrCh <- workerClient.Start(workerCtx)
	}()

	t.Cleanup(func() {
		cancel()
		stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer stopCancel()
		_ = workerClient.Stop(stopCtx)
		select {
		case err := <-workerErrCh:
			if err != nil {
				t.Logf("worker exited with error during cleanup: %v", err)
			}
		case <-time.After(2 * time.Second):
		}
	})

	queued, err := itemJobEnqueuer.EnqueueAnalyzeUpload(authCtx, service.EnqueueAnalyzeUploadInput{
		Job:               service.CreateJobInput{UserID: userID, Label: "source.png", Payload: jobPayload},
		SourceImageKey:    sourceImageKey,
		SourceContentType: "image/png",
		SourceFilename:    "source.png",
	})
	require.NoError(t, err)
	jobID := queued.RiverJobID
	require.Positive(t, jobID)

	require.Eventuallyf(t, func() bool {
		select {
		case err := <-workerErrCh:
			if err != nil {
				t.Logf("worker exited early: %v", err)
			}
			return false
		default:
		}

		items, err := itemService.ListItems(authCtx)
		if err != nil || len(items) != 1 {
			return false
		}

		item := items[0]
		return item.Name == "Queued Shirt" && item.ImageURL != ""
	}, 30*time.Second, 100*time.Millisecond, "job %d did not create an item", jobID)

	items, err := itemService.ListItems(authCtx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Queued Shirt", items[0].Name)
	require.Equal(t, "Tops", items[0].Category)
	require.Equal(t, "TestBrand", items[0].Brand)
	require.Equal(t, "Blue", items[0].Color)
	require.Contains(t, items[0].ImageURL, "/images/items/")
	require.False(t, photoStorage.deleted(sourceImageKey), "the worker leaves deletion to the cleaner")
	require.NoError(t, newUploadObjectCleaner(t, pool, photoStorage).RunOnce(t.Context()))
	require.True(t, photoStorage.deleted(sourceImageKey))
	key, ok := strings.CutPrefix(items[0].ImageURL, "/images/")
	require.True(t, ok)
	require.False(t, photoStorage.deleted(key), "the draft keeps its photo")

	completedJobs, err := itemUploadStore.ListRecentJobsByKind(authCtx, userID, service.ItemAnalyzeUploadJobKind, int32(10))
	require.NoError(t, err)
	require.Len(t, completedJobs, 1)
	require.Equal(t, service.JobStatusCompleted, completedJobs[0].Status)
	require.True(t, completedJobs[0].HasResource)

	require.Eventually(t, func() bool {
		var state string
		err = pool.QueryRow(t.Context(), `SELECT state::text FROM river_job WHERE id = $1`, jobID).Scan(&state)
		require.NoError(t, err)
		return state == "completed"
	}, 10*time.Second, 100*time.Millisecond)
}

func TestIntegrationWorker_RetryingUploadShowsRetryingThenAdded(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	uploads := appstore.NewItemUploadStore(queries)
	photos := newMemoryPhotoStorage()
	queueStore, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, queueStore)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects: appstore.NewUploadObjectStore(pool),
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)), Queries: queries,
		Transactions: appstore.NewItemTransactions(pool), Uploads: uploads,
		Images: service.ItemImagePipeline{Storage: photos, BackgroundRemover: fakeBgRemover{}},
		AI:     service.ItemAI{Analyzer: &failOnceDescriber{}},
		Jobs:   enqueuer,
	})
	handler := jobs.NewJobHandler()
	handler.Register(service.ItemAnalyzeUploadJobKind, &jobprocessors.AnalyzeUpload{Svc: itemService})
	workerClient, err := jobs.NewWorkerClient(pool, handler, jobs.WorkerConfig{})
	require.NoError(t, err)
	userID := createUser(t, pool)
	authCtx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	require.NoError(t, photos.UploadImage(authCtx, userID, mustCreateTestPNG(t), "items/source.png", "image/png"))
	workerCtx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() {
		cancel()
		stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(t.Context()), 10*time.Second)
		defer stopCancel()
		_ = workerClient.Stop(stopCtx)
	})
	go func() { _ = workerClient.Start(workerCtx) }()

	queued, err := enqueuer.EnqueueAnalyzeUpload(authCtx, service.EnqueueAnalyzeUploadInput{
		Job:            service.CreateJobInput{UserID: userID, Label: "source.png", Payload: []byte(`{}`)},
		SourceImageKey: "items/source.png", SourceContentType: "image/png", SourceFilename: "source.png",
	})
	require.NoError(t, err)

	riverState := func() string {
		var state string
		require.NoError(t, pool.QueryRow(t.Context(), `SELECT state::text FROM river_job WHERE id = $1`, queued.RiverJobID).Scan(&state))
		return state
	}
	require.Eventually(t, func() bool {
		upload, err := itemService.GetItemUpload(authCtx, userID, queued.ID)
		return err == nil && upload.Status == service.ItemUploadStatusRetrying
	}, 30*time.Second, 50*time.Millisecond, "upload never showed retrying")
	require.Contains(t, []string{"retryable", "available", "running"}, riverState())

	require.Eventually(t, func() bool {
		upload, err := itemService.GetItemUpload(authCtx, userID, queued.ID)
		return err == nil && upload.Status == service.ItemUploadStatusCompleted
	}, 60*time.Second, 100*time.Millisecond, "upload never completed after retry")
	upload, err := itemService.GetItemUpload(authCtx, userID, queued.ID)
	require.NoError(t, err)
	require.Empty(t, upload.ErrorMessage)
	require.NotNil(t, upload.CreatedItem)
	items, err := itemService.ListItems(authCtx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Eventually(t, func() bool { return riverState() == "completed" }, 10*time.Second, 50*time.Millisecond)
}

func TestIntegrationWorker_CancelRunningJob(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queueStore, err := storequeue.New(pool)
	require.NoError(t, err)

	processor := &blockingProcessor{
		started:   make(chan struct{}, 1),
		cancelled: make(chan struct{}, 1),
	}
	handler := jobs.NewJobHandler()
	handler.Register(service.ItemAnalyzeUploadJobKind, processor)

	workerClient, err := jobs.NewWorkerClient(pool, handler, jobs.WorkerConfig{})
	require.NoError(t, err)

	userID := createUser(t, pool)
	authCtx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

	workerCtx, workerCancel := context.WithCancel(t.Context())
	defer workerCancel()

	// Start returns once River has wired up its work cancel func. Calling StopAndCancel
	// before then cancels nothing, so the running job never sees ctx.Done().
	require.NoError(t, workerClient.Start(workerCtx))

	itemJobEnqueuer := jobprocessors.NewJobEnqueuer(pool, queueStore)
	queued, err := itemJobEnqueuer.EnqueueAnalyzeUpload(authCtx, service.EnqueueAnalyzeUploadInput{
		Job:               service.CreateJobInput{UserID: userID, Label: "source.png", Payload: []byte(`{}`)},
		SourceImageKey:    "items/source.png",
		SourceContentType: "image/png",
		SourceFilename:    "source.png",
	})
	require.NoError(t, err)
	riverJobID := queued.RiverJobID
	require.Positive(t, riverJobID)

	select {
	case <-processor.started:
		t.Log("job started processing")
	case <-time.After(30 * time.Second):
		t.Fatalf("job %d did not start within 30s", riverJobID)
	}

	stopCtx, stopCancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer stopCancel()
	err = workerClient.StopAndCancel(stopCtx)
	require.NoError(t, err, "StopAndCancel should complete without error")

	select {
	case <-processor.cancelled:
	default:
		t.Fatal("running job context was not cancelled")
	}
}

func mustCreateTestPNG(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func createUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(),
		`INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id, id.String()+"@test.com", "Test User", "test-sub-"+id.String(), "test",
	)
	require.NoError(t, err)

	return id
}

func newMemoryPhotoStorage() *memoryPhotoStorage {
	return &memoryPhotoStorage{objects: make(map[string]storedObject)}
}

func (s *memoryPhotoStorage) UploadImage(_ context.Context, _ uuid.UUID, data []byte, key string, contentType string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	copied := append([]byte(nil), data...)
	s.objects[key] = storedObject{data: copied, contentType: contentType}
	s.uploadedKeys = append(s.uploadedKeys, key)
	return nil
}

func (s *memoryPhotoStorage) GetImage(_ context.Context, key string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.objects[key]
	if !ok {
		return nil, "", fmt.Errorf("image %q not found", key)
	}

	return append([]byte(nil), obj.data...), obj.contentType, nil
}

func (s *memoryPhotoStorage) DeleteImage(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.objects, key)
	s.deletedKeys = append(s.deletedKeys, key)
	return nil
}

func (s *memoryPhotoStorage) deleted(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Contains(s.deletedKeys, key)
}

type fakeImageDescriber struct{}

func (d fakeImageDescriber) AnalyzeImage(context.Context, string) (ai.AnalyzeResult, error) {
	return ai.AnalyzeResult{
		Name:        "Queued Shirt",
		Description: "Analyzed in worker",
		Category:    "Tops",
		Brand:       "TestBrand",
		Color:       "Blue",
	}, nil
}

type fakeBgRemover struct{}

func (r fakeBgRemover) RemoveBackground(context.Context, []byte) ([]byte, error) {
	return []byte("clean-png"), nil
}

type failOnceDescriber struct {
	calls atomic.Int32
}

func (d *failOnceDescriber) AnalyzeImage(ctx context.Context, img string) (ai.AnalyzeResult, error) {
	if d.calls.Add(1) == 1 {
		return ai.AnalyzeResult{}, errors.New("openai: 503")
	}
	return fakeImageDescriber{}.AnalyzeImage(ctx, img)
}

type blockingProcessor struct {
	started   chan struct{}
	cancelled chan struct{}
}

func (p *blockingProcessor) Process(ctx context.Context, _ json.RawMessage) error {
	select {
	case p.started <- struct{}{}:
	default:
	}

	<-ctx.Done()
	select {
	case p.cancelled <- struct{}{}:
	default:
	}

	return ctx.Err()
}

type memoryPhotoStorage struct {
	mu           sync.Mutex
	objects      map[string]storedObject
	deletedKeys  []string
	uploadedKeys []string
}

type storedObject struct {
	data        []byte
	contentType string
}

func newUploadObjectCleaner(t *testing.T, pool *pgxpool.Pool, photos service.ImageStorage) *service.UploadObjectCleaner {
	t.Helper()
	cleaner, err := service.NewUploadObjectCleaner(service.NewUploadObjectCleanerInput{
		Store: appstore.NewUploadObjectStore(pool), Objects: photos, Logger: slog.New(slog.DiscardHandler), Meter: noop.NewMeterProvider().Meter("test"),
	})
	require.NoError(t, err)
	return cleaner
}
