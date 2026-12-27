package jobs_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationWorker_ItemPhotosRunOneJobEach(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	photoStorage := newMemoryPhotoStorage()
	queueStore, err := storequeue.New(pool)
	require.NoError(t, err)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      appstore.NewItemUploadStore(queries),
		Images:       service.ItemImagePipeline{Storage: photoStorage, BackgroundRemover: fakeBgRemover{}},
		Jobs:         jobprocessors.NewJobEnqueuer(pool, queueStore),
	})
	handler := jobs.NewJobHandler()
	handler.Register(service.ItemPhotoJobKind, &jobprocessors.ItemPhoto{Svc: itemService})
	workerClient, err := jobs.NewWorkerClient(pool, handler, jobs.WorkerConfig{})
	require.NoError(t, err)

	userID := createUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Navy Oxford Shirt", Category: "Tops", ImageURL: "/images/cover.png"})
	require.NoError(t, err)

	uploads := []struct {
		name           string
		data           []byte
		keepBackground bool
	}{
		{name: "back.png", data: mustCreateTestPNG(t)},
		{name: "broken.png", data: gothreadstest.PNGHeader(10, 10)},
		{name: "label.png", data: mustCreateTestPNG(t), keepBackground: true},
	}
	for _, u := range uploads {
		queued, err := itemService.AddItemPhoto(ctx, service.AddItemPhotoInput{
			UserID: userID, ItemID: item.ID, Filename: u.name, ImageData: u.data, KeepBackground: u.keepBackground,
		})
		require.NoError(t, err)
		require.Equal(t, service.ItemUploadStatusQueued, queued.Status)
	}

	var riverJobs int
	require.NoError(t, pool.QueryRow(t.Context(),
		`SELECT count(*) FROM river_job WHERE args->>'kind' = $1 AND args->>'user_id' = $2`, service.ItemPhotoJobKind, userID.String(),
	).Scan(&riverJobs))
	require.Equal(t, len(uploads), riverJobs, "each photo gets its own River job")
	pending, err := itemService.CountPendingItemPhotos(ctx, userID, item.ID)
	require.NoError(t, err)
	require.Equal(t, len(uploads), pending)

	startWorker(t, workerClient)

	require.Eventually(t, func() bool {
		pending, err := itemService.CountPendingItemPhotos(ctx, userID, item.ID)
		return err == nil && pending == 0
	}, 30*time.Second, 100*time.Millisecond)

	listed, err := itemService.ListRecentItemUploads(ctx, userID, 20)
	require.NoError(t, err)
	byName := map[string]service.ItemUpload{}
	for _, u := range listed {
		byName[u.SourceFilename] = u
	}
	require.Len(t, byName, len(uploads))
	require.Equal(t, service.ItemUploadStatusCompleted, byName["back.png"].Status)
	require.Equal(t, service.ItemUploadStatusCompleted, byName["label.png"].Status)
	require.Equal(t, service.ItemUploadStatusFailed, byName["broken.png"].Status, "a bad photo fails alone")
	require.Equal(t, "Couldn't read that photo. Try a JPG, PNG or WebP.", byName["broken.png"].ErrorMessage)

	saved, err := itemService.GetItem(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "/images/cover.png", saved.ImageURL, "new photos don't replace the cover")
	require.Len(t, saved.Photos, 2)
	stored := map[string][]byte{}
	for _, u := range []string{"back.png", "label.png"} {
		url := byName[u].Photo.PhotoURL
		require.Contains(t, []string{saved.Photos[0].ImageURL, saved.Photos[1].ImageURL}, url)
		key, ok := strings.CutPrefix(url, "/images/")
		require.True(t, ok)
		stored[u], _, err = photoStorage.GetImage(ctx, key)
		require.NoError(t, err)
	}
	require.Equal(t, []byte("clean-png"), stored["back.png"], "background removed")
	require.NotEqual(t, []byte("clean-png"), stored["label.png"], "keep background stores the photo as uploaded")

	require.NoError(t, newUploadObjectCleaner(t, pool, photoStorage).RunOnce(t.Context()))
	for _, u := range photoStorage.uploadedKeys {
		if strings.Contains(u, "/photos/") {
			require.False(t, photoStorage.deleted(u), "saved photos are kept")
		}
	}
	var claimed int
	require.NoError(t, gothreadstest.OwnerPool(t, pool).QueryRow(t.Context(),
		`SELECT count(*) FROM upload_objects WHERE user_id = $1 AND role = 'original' AND state = 'deleted'`, userID,
	).Scan(&claimed))
	require.Equal(t, 2, claimed, "originals of saved photos are cleaned up")
}

func startWorker(t *testing.T, client interface {
	Start(context.Context) error
	Stop(context.Context) error
},
) {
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
