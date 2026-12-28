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
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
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
