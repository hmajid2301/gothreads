package mcp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/productpage"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationMCPItemPhotos(t *testing.T) {
	t.Parallel()

	png := encodePNG(t)
	photoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	t.Cleanup(photoServer.Close)
	storage := newMemoryImageStorage()
	rembg := &countingBgRemover{}
	var worker photoWorker
	env := newIntegrationEnvWith(t, integrationDeps{
		images: productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true}),
		items: func(pool *pgxpool.Pool) *service.ItemService {
			queries := db.New(pool)
			queue, err := storequeue.New(pool)
			require.NoError(t, err)
			items := service.NewItemService(service.NewItemServiceInput{
				Objects:      store.NewUploadObjectStore(pool),
				Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
				Queries:      queries,
				Transactions: store.NewItemTransactions(pool),
				Uploads:      store.NewItemUploadStore(queries),
				Images:       service.ItemImagePipeline{Storage: storage, BackgroundRemover: rembg},
				Jobs:         jobprocessors.NewJobEnqueuer(pool, queue),
			})
			handler := jobs.NewJobHandler()
			handler.Register(service.ItemPhotoJobKind, &jobprocessors.ItemPhoto{Svc: items})
			client, err := jobs.NewWorkerClient(pool, handler, jobs.WorkerConfig{})
			require.NoError(t, err)
			worker = client
			return items
		},
	})
	startPhotoWorker(t, worker)
	env.createUser(t, "hank")
	token := env.provider.IssueToken(t, map[string]any{"sub": "hank", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	b64 := base64.StdEncoding.EncodeToString(png)

	created := env.callTool(t, token, "create_item", fmt.Sprintf(`{"name":"Navy rib socks","category":"Accessories","accessory_type":"Socks","photos":[{"image_base64":%q}]}`, b64))

	require.False(t, created.IsError, textOf(created))
	item := decodeResult[itemResult](t, created)
	require.Len(t, item.PhotoUploads, 1)
	assert.Equal(t, "processing", item.PhotoUploads[0].Status, item.PhotoUploads[0].Error)
	require.NotEmpty(t, item.PhotoUploads[0].UploadID)

	cover := waitForPhotoUpload(t, env, token, item.PhotoUploads[0].UploadID)
	assert.True(t, cover.Cover)
	assert.False(t, cover.BackgroundKept)
	assert.Equal(t, []byte("clean-png"), storage.get(t, cover.PhotoURL), "background removed")
	afterCreate := getItemResult(t, env, token, item.ID)
	assert.Equal(t, cover.PhotoURL, afterCreate.ImageURL)
	assert.Equal(t, []itemPhotoResult{{URL: cover.PhotoURL, Cover: true}}, afterCreate.Photos)

	kept := env.callTool(t, token, "update_item", fmt.Sprintf(`{"id":%q,"photos":[{"image_base64":%q,"keep_background":true}]}`, item.ID, b64))

	require.False(t, kept.IsError, textOf(kept))
	keptUploads := decodeResult[itemResult](t, kept).PhotoUploads
	require.Len(t, keptUploads, 1)
	keptPhoto := waitForPhotoUpload(t, env, token, keptUploads[0].UploadID)
	assert.False(t, keptPhoto.Cover)
	assert.True(t, keptPhoto.BackgroundKept)
	assert.NotEqual(t, []byte("clean-png"), storage.get(t, keptPhoto.PhotoURL), "keep background stores the photo as sent")

	fromURL := env.callTool(t, token, "update_item", fmt.Sprintf(`{"id":%q,"photos":[{"url":%q}]}`, item.ID, fmt.Sprintf("%s/navy-socks.png", photoServer.URL)))

	require.False(t, fromURL.IsError, textOf(fromURL))
	urlUploads := decodeResult[itemResult](t, fromURL).PhotoUploads
	require.Len(t, urlUploads, 1)
	assert.Equal(t, "processing", urlUploads[0].Status, urlUploads[0].Error)
	urlPhoto := waitForPhotoUpload(t, env, token, urlUploads[0].UploadID)
	assert.False(t, urlPhoto.Cover)
	final := getItemResult(t, env, token, item.ID)
	assert.Equal(t, cover.PhotoURL, final.ImageURL)
	require.Len(t, final.Photos, 3)
	assert.ElementsMatch(t, []string{cover.PhotoURL, keptPhoto.PhotoURL, urlPhoto.PhotoURL}, []string{final.Photos[0].URL, final.Photos[1].URL, final.Photos[2].URL})
	assert.True(t, final.Photos[0].Cover)
	assert.Equal(t, int32(2), rembg.calls.Load(), "keep_background skips background removal")
	assert.Equal(t, "Navy rib socks", final.Name)
}

type itemResult struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	ImageURL     string            `json:"image_url"`
	Photos       []itemPhotoResult `json:"photos"`
	PhotoUploads []struct {
		Status   string `json:"status"`
		UploadID string `json:"upload_id"`
		Error    string `json:"error"`
	} `json:"photo_uploads"`
}

type itemPhotoResult struct {
	ID    string `json:"id,omitempty"`
	URL   string `json:"url"`
	Cover bool   `json:"cover,omitempty"`
}

type photoUploadResult struct {
	Status         string `json:"status"`
	Error          string `json:"error"`
	PhotoURL       string `json:"photo_url"`
	Cover          bool   `json:"cover"`
	BackgroundKept bool   `json:"background_kept"`
}

func waitForPhotoUpload(t *testing.T, env *integrationEnv, token, uploadID string) photoUploadResult {
	t.Helper()

	var got photoUploadResult
	require.Eventually(t, func() bool {
		result := env.callTool(t, token, "get_photo_upload", fmt.Sprintf(`{"id":%q}`, uploadID))
		if result.IsError {
			return false
		}
		got = decodeResult[photoUploadResult](t, result)
		return got.Status != "processing"
	}, 30*time.Second, 100*time.Millisecond)
	require.Equal(t, "done", got.Status, got.Error)
	return got
}

func getItemResult(t *testing.T, env *integrationEnv, token, id string) itemResult {
	t.Helper()

	result := env.callTool(t, token, "get_item", fmt.Sprintf(`{"id":%q}`, id))
	require.False(t, result.IsError, textOf(result))
	return decodeResult[itemResult](t, result)
}

func decodeResult[T any](t *testing.T, result mcp.CallToolResult) T {
	t.Helper()

	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	var out T
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

type photoWorker interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

func startPhotoWorker(t *testing.T, client photoWorker) {
	t.Helper()

	workerCtx, cancel := context.WithCancel(t.Context())
	errCh := make(chan error, 1)
	go func() { errCh <- client.Start(workerCtx) }()
	t.Cleanup(func() {
		cancel()
		stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(t.Context()), 10*time.Second)
		defer stopCancel()
		_ = client.Stop(stopCtx)
		select {
		case err := <-errCh:
			if err != nil {
				t.Logf("worker exited with error during cleanup: %v", err)
			}
		case <-time.After(2 * time.Second):
		}
	})
}

type countingBgRemover struct {
	calls atomic.Int32
}

func (r *countingBgRemover) RemoveBackground(context.Context, []byte) ([]byte, error) {
	r.calls.Add(1)
	return []byte("clean-png"), nil
}

type memoryImageStorage struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func newMemoryImageStorage() *memoryImageStorage {
	return &memoryImageStorage{objects: map[string][]byte{}}
}

func (s *memoryImageStorage) UploadImage(_ context.Context, _ uuid.UUID, data []byte, key string, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = bytes.Clone(data)
	return nil
}

func (s *memoryImageStorage) GetImage(_ context.Context, key string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.objects[key]
	if !ok {
		return nil, "", fmt.Errorf("failed to get image %s: %w", key, service.ErrNotFound)
	}
	return data, "image/png", nil
}

func (s *memoryImageStorage) DeleteImage(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	return nil
}

func (s *memoryImageStorage) get(t *testing.T, photoURL string) []byte {
	t.Helper()

	key, ok := strings.CutPrefix(photoURL, "/images/")
	require.True(t, ok, photoURL)
	data, _, err := s.GetImage(t.Context(), key)
	require.NoError(t, err)
	return data
}
