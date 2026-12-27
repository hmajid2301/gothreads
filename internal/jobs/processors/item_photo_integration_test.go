package processors_test

import (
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
		Images:       service.ItemImagePipeline{Storage: photoStorage, BackgroundRemover: integrationBgRemover{}},
	})
	processor := &jobprocessors.ItemPhoto{Svc: itemService}
	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

	tests := []struct {
		name      string
		cover     string
		makeCover bool
	}{
		{name: "make cover moves the old cover into the photos", cover: "/images/cover.png", makeCover: true},
		{name: "an item without a cover gets the photo as its cover", cover: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Grey Flannel Trousers", Category: "Bottoms", ImageURL: tt.cover})
			require.NoError(t, err)
			jobID := createProcessorJob(t, ctx, queries, userID, service.ItemPhotoJobKind, "back.png")
			require.NoError(t, photoStorage.UploadImage(ctx, userID, mustCreateProcessorTestPNG(t), "items/source.png", "image/png"))

			require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.ItemPhotoJob{
				JobID: jobID, ItemID: item.ID, SourceImageKey: "items/source.png", MakeCover: tt.makeCover,
			})))

			saved, err := itemService.GetItem(ctx, item.ID)
			require.NoError(t, err)
			require.Contains(t, saved.ImageURL, "/photos/")
			if tt.cover == "" {
				require.Empty(t, saved.Photos)
			} else {
				require.Len(t, saved.Photos, 1)
				require.Equal(t, tt.cover, saved.Photos[0].ImageURL)
			}
		})
	}
}
