package processors_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"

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

func TestIntegrationItemPhoto_ProcessCover(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	photoStorage := newIntegrationMemoryPhotoStorage()
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      appstore.NewUploadObjectStore(pool),
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      appstore.NewItemUploadStore(queries),
		Images:       service.ItemImagePipeline{Storage: photoStorage, BackgroundRemover: photoCutout(t)},
	})
	processor := &jobprocessors.ItemPhoto{Svc: itemService}
	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

	tests := []struct {
		name           string
		cover          string
		makeCover      bool
		keepBackground bool
		wantCover      bool
		swatch         string
		wantSwatch     string
	}{
		{name: "make cover moves the old cover into the photos", cover: "/images/cover.png", makeCover: true, wantCover: true, wantSwatch: "Navy"},
		{name: "an item without a cover gets the photo as its cover", wantCover: true, wantSwatch: "Navy"},
		{name: "making cover preserves a chosen swatch", cover: "/images/cover.png", makeCover: true, wantCover: true, swatch: "Pink", wantSwatch: "Pink"},
		{name: "a photo added to an item with a cover stays a photo", cover: "/images/cover.png"},
		{name: "keep background is recorded on the result", cover: "/images/cover.png", keepBackground: true, makeCover: true, wantCover: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Grey Flannel Trousers", Category: "Bottoms", ImageURL: tt.cover, ColorSwatch: tt.swatch})
			require.NoError(t, err)
			jobID := createProcessorJob(t, ctx, queries, userID, service.ItemPhotoJobKind, "back.png")
			require.NoError(t, photoStorage.UploadImage(ctx, userID, mustCreateProcessorTestPNG(t), "items/source.png", "image/png"))

			require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.ItemPhotoJob{
				JobID: jobID, ItemID: item.ID, SourceImageKey: "items/source.png", MakeCover: tt.makeCover, KeepBackground: tt.keepBackground,
			})))

			saved, err := itemService.GetItem(ctx, item.ID)
			require.NoError(t, err)
			upload, err := itemService.GetItemUpload(ctx, userID, jobID)
			require.NoError(t, err)
			require.NotNil(t, upload.Photo)
			require.Equal(t, tt.wantCover, upload.Photo.Cover)
			require.Equal(t, tt.keepBackground, upload.Photo.BackgroundKept)
			require.Equal(t, tt.wantSwatch, saved.ColorSwatch)
			switch {
			case !tt.wantCover:
				require.Equal(t, tt.cover, saved.ImageURL)
				require.Len(t, saved.Photos, 1)
				require.Equal(t, upload.Photo.PhotoURL, saved.Photos[0].ImageURL)
			case tt.cover == "":
				require.Equal(t, upload.Photo.PhotoURL, saved.ImageURL)
				require.Empty(t, saved.Photos)
			default:
				require.Equal(t, upload.Photo.PhotoURL, saved.ImageURL)
				require.Len(t, saved.Photos, 1)
				require.Equal(t, tt.cover, saved.Photos[0].ImageURL)
			}
		})
	}
}

func TestIntegrationItemPhoto_ExistingBackground(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	q := db.New(pool)
	storage := newIntegrationMemoryPhotoStorage()
	svc := service.NewItemService(service.NewItemServiceInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Queries: q,
		Transactions: appstore.NewItemTransactions(pool), Uploads: appstore.NewItemUploadStore(q),
		Images: service.ItemImagePipeline{Storage: storage, BackgroundRemover: photoCutout(t)},
	})
	user := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user, IsAuthenticated: true})
	const key, original = "items/source.png", "/images/items/source.png"
	require.NoError(t, storage.UploadImage(ctx, user, mustCreateProcessorTestPNG(t), key, "image/png"))
	for _, tc := range []struct{ name, cover, swatch, wantSwatch string }{
		{name: "cover", cover: original, wantSwatch: "Navy"},
		{name: "chosen swatch", cover: original, swatch: "Pink", wantSwatch: "Pink"},
		{name: "detail", cover: "/images/other.png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item, err := svc.CreateItem(ctx, user, service.CreateItemInput{Name: "Oxford shirt", Category: "Tops", ImageURL: tc.cover, ColorSwatch: tc.swatch})
			require.NoError(t, err)
			if tc.cover != original {
				_, err = q.CreateItemPhoto(ctx, db.CreateItemPhotoParams{ItemID: item.ID, ImageUrl: original, MaxPhotos: 8})
				require.NoError(t, err)
			}
			job, err := q.CreateJob(ctx, db.CreateJobParams{
				UserID: user, Kind: service.ItemPhotoJobKind, Status: db.JobStatusPending,
				Payload: mustJSON(t, jobpayloads.ItemPhotoState{ItemID: item.ID.String(), ExistingPhotoURL: original}),
			})
			require.NoError(t, err)

			cutout, err := svc.ProcessItemPhoto(ctx, service.ProcessItemPhotoInput{JobID: job.ID, ItemID: item.ID, SourceImageKey: key})
			require.NoError(t, err)
			saved, err := svc.GetItem(ctx, item.ID)
			require.NoError(t, err)
			require.Equal(t, tc.wantSwatch, saved.ColorSwatch)
			require.Equal(t, original, saved.Photos[0].ImageURL)
			if tc.cover == original {
				require.Equal(t, cutout.ImageURL, saved.ImageURL)
				require.NotNil(t, saved.ImageLuminance)
			} else {
				require.Equal(t, tc.cover, saved.ImageURL)
				require.Equal(t, cutout.ImageURL, saved.Photos[1].ImageURL)
				require.NotNil(t, saved.Photos[1].Luminance)
			}

			require.NoError(t, svc.UndoPhotoBackground(ctx, service.PhotoBackgroundJobInput{ItemID: item.ID, JobID: job.ID}))
			saved, err = svc.GetItem(ctx, item.ID)
			require.NoError(t, err)
			require.Equal(t, tc.cover, saved.ImageURL)
			if tc.cover == original {
				require.Empty(t, saved.Photos)
			} else {
				require.Len(t, saved.Photos, 1)
				require.Equal(t, original, saved.Photos[0].ImageURL)
			}
		})
	}
}

func TestIntegrationItemPhoto_BulkBackgroundReview(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	q := db.New(pool)
	storage := newIntegrationMemoryPhotoStorage()
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	svc := service.NewItemService(service.NewItemServiceInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Queries: q,
		Transactions: appstore.NewItemTransactions(pool), Uploads: appstore.NewItemUploadStore(q),
		Images: service.ItemImagePipeline{Storage: storage, BackgroundRemover: photoCutout(t)},
		Jobs:   jobprocessors.NewJobEnqueuer(pool, queue),
	})
	user := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user, IsAuthenticated: true})
	covers := map[uuid.UUID]string{}
	var ids []uuid.UUID
	const broken = "Broken.png"
	for _, name := range []string{"Oxford shirt", "Chore jacket", "Cardigan", "Broken"} {
		key := name + ".png"
		data := mustCreateProcessorTestPNG(t)
		if key == broken {
			data = []byte("not an image")
		}
		require.NoError(t, storage.UploadImage(ctx, user, data, key, "image/png"))
		item, err := svc.CreateItem(ctx, user, service.CreateItemInput{Name: name, Category: "Tops", ImageURL: "/images/" + key})
		require.NoError(t, err)
		ids = append(ids, item.ID)
		covers[item.ID] = item.ImageURL
	}

	queued, err := svc.QueueBulkPhotoBackgrounds(ctx, ids)
	require.NoError(t, err)
	require.Equal(t, 4, queued.Queued)
	var jobs, lowPriority int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE priority = 4) FROM river_job WHERE queue = 'ai'`).Scan(&jobs, &lowPriority))
	require.Equal(t, 4, jobs)
	require.Equal(t, jobs, lowPriority)
	_, err = svc.UndoBulkPhotoBackgrounds(ctx, queued.BatchID)
	require.ErrorIs(t, err, service.ErrPhotoBackgroundQueued)
	rows, err := q.ListPhotoBackgroundReview(ctx, user)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	for _, row := range rows {
		key := strings.TrimPrefix(row.OriginalUrl, "/images/")
		_, err := svc.ProcessItemPhoto(ctx, service.ProcessItemPhotoInput{JobID: row.JobID, ItemID: row.ItemID, SourceImageKey: key})
		if key == broken {
			require.ErrorIs(t, err, service.ErrJobPermanent)
		} else {
			require.NoError(t, err)
		}
	}
	ready, err := svc.PhotoBackgroundBatches(ctx)
	require.NoError(t, err)
	require.Len(t, ready, 1)
	require.Len(t, ready[0].Photos, 3)
	require.Equal(t, 1, ready[0].Failed)
	require.True(t, ready[0].HasNotice)
	notified, err := svc.TakePhotoBackgroundNotice(ctx, queued.BatchID)
	require.NoError(t, err)
	require.True(t, notified)
	notified, err = svc.TakePhotoBackgroundNotice(ctx, queued.BatchID)
	require.NoError(t, err)
	require.False(t, notified)
	keep, undo := ready[0].Photos[0], ready[0].Photos[1]
	foreign := identity.SetInContext(t.Context(), identity.User{UserID: createProcessorUser(t, pool), IsAuthenticated: true})
	_, err = svc.UndoBulkPhotoBackgrounds(foreign, queued.BatchID)
	require.ErrorIs(t, err, service.ErrItemNotFound)

	require.NoError(t, svc.KeepPhotoBackground(ctx, keep.JobID))
	require.NoError(t, svc.UndoPhotoBackground(ctx, service.PhotoBackgroundJobInput{ItemID: undo.ItemID, JobID: undo.JobID}))
	n, err := svc.UndoBulkPhotoBackgrounds(ctx, queued.BatchID)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	ready, err = svc.PhotoBackgroundBatches(ctx)
	require.NoError(t, err)
	require.Empty(t, ready)
	for _, id := range ids {
		item, err := svc.GetItem(ctx, id)
		require.NoError(t, err)
		if id == keep.ItemID {
			require.Equal(t, keep.CutoutURL, item.ImageURL)
			require.Len(t, item.Photos, 1)
			require.Equal(t, covers[id], item.Photos[0].ImageURL)
		} else {
			require.Equal(t, covers[id], item.ImageURL)
			require.Empty(t, item.Photos)
		}
	}
}

type cutoutBgRemover []byte

func (r cutoutBgRemover) RemoveBackground(context.Context, []byte) ([]byte, error) {
	return r, nil
}

func photoCutout(t *testing.T) cutoutBgRemover {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 20, 20))
	draw.Draw(img, image.Rect(4, 4, 16, 16), image.NewUniform(color.NRGBA{R: 31, G: 42, B: 68, A: 255}), image.Point{}, draw.Src)
	var data bytes.Buffer
	require.NoError(t, png.Encode(&data, img))
	return data.Bytes()
}
