package jobs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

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
	itemStore := appstore.NewItemStore(queries)
	itemUploadStore := appstore.NewItemUploadStore(queries)
	photoStorage := newMemoryPhotoStorage()
	queueStore, err := storequeue.New(pool)
	require.NoError(t, err)
	handler := jobs.NewJobHandler()
	itemJobEnqueuer := jobprocessors.NewJobEnqueuer(queueStore)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Logger:  logger,
		Store:   itemStore,
		Uploads: itemUploadStore,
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

	workerClient, err := jobs.NewWorkerClient(pool, handler)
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
	jobRow, err := itemUploadStore.CreateJob(authCtx, service.CreateJobInput{
		UserID:  userID,
		Kind:    service.ItemAnalyzeUploadJobKind,
		Label:   "source.png",
		Status:  service.JobStatusPending,
		Payload: jobPayload,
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

	jobID, err := itemJobEnqueuer.EnqueueAnalyzeUpload(authCtx, service.EnqueueAnalyzeUploadInput{
		UserID:            userID,
		JobID:             jobRow.ID,
		SourceImageKey:    sourceImageKey,
		SourceContentType: "image/png",
		SourceFilename:    "source.png",
	})
	require.NoError(t, err)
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

		items, err := itemStore.ListItems(authCtx)
		if err != nil || len(items) != 1 {
			return false
		}

		item := items[0]
		return item.Name == "Queued Shirt" && item.ImageURL != ""
	}, 30*time.Second, 100*time.Millisecond, "job %d did not create an item", jobID)

	items, err := itemStore.ListItems(authCtx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "Queued Shirt", items[0].Name)
	require.Equal(t, "Tops", items[0].Category)
	require.Equal(t, "TestBrand", items[0].Brand)
	require.Equal(t, "Blue", items[0].Color)
	require.Contains(t, items[0].ImageURL, "/images/items/")
	// The source image is deleted after the item is created, so wait for it rather than racing.
	require.Eventually(t, func() bool { return photoStorage.deleted(sourceImageKey) }, 5*time.Second, 50*time.Millisecond)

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

// TestIntegrationWorker_CancelRunningJob verifies that stopping the
// worker with StopAndCancel cancels in-flight job contexts and the processor
// observes the cancellation.
//
// River's JobCancel API uses asynchronous LISTEN/NOTIFY for cancellation
// propagation which is unreliable under test DB contention, so we test
// cancellation via StopAndCancel which synchronously cancels the work context.
// DB-level job cancellation (river_job.state = cancelled) is tested in the
// queue Store integration tests.
func TestIntegrationWorker_CancelRunningJob(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queueStore, err := storequeue.New(pool)
	require.NoError(t, err)

	processor := &blockingProcessor{
		started: make(chan struct{}, 1),
	}
	handler := jobs.NewJobHandler()
	handler.Register(service.ItemAnalyzeUploadJobKind, processor)

	workerClient, err := jobs.NewWorkerClient(pool, handler)
	require.NoError(t, err)

	userID := createUser(t, pool)
	authCtx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	jobID := uuid.Must(uuid.NewV7())

	workerCtx, workerCancel := context.WithCancel(t.Context())
	defer workerCancel()

	go func() {
		_ = workerClient.Start(workerCtx)
	}()

	itemJobEnqueuer := jobprocessors.NewJobEnqueuer(queueStore)
	riverJobID, err := itemJobEnqueuer.EnqueueAnalyzeUpload(authCtx, service.EnqueueAnalyzeUploadInput{
		UserID:            userID,
		JobID:             jobID,
		SourceImageKey:    "items/source.png",
		SourceContentType: "image/png",
		SourceFilename:    "source.png",
	})
	require.NoError(t, err)
	require.Positive(t, riverJobID)

	select {
	case <-processor.started:
		t.Log("job started processing")
	case <-time.After(30 * time.Second):
		t.Fatalf("job %d did not start within 30s", riverJobID)
	}

	stopCtx, stopCancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer stopCancel()
	err = workerClient.StopAndCancel(stopCtx)
	require.NoError(t, err, "StopAndCancel should complete without error")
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

type blockingProcessor struct {
	started chan struct{}
}

func (p *blockingProcessor) Process(ctx context.Context, _ json.RawMessage) error {
	select {
	case p.started <- struct{}{}:
	default:
	}

	<-ctx.Done()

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
