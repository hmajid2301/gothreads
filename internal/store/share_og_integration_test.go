package store_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/config"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/service/ogcard"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/store/s3"
)

func TestIntegrationShareRevokePurgesOGCards(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		link func(t *testing.T, ctx context.Context, pool *pgxpool.Pool, ownerID uuid.UUID) service.CreateShareLinkParams
	}{
		{
			name: "outfit link",
			link: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool, ownerID uuid.UUID) service.CreateShareLinkParams {
				outfit := createOutfitWith(t, ctx, db.New(pool), ownerID, "Weekend")
				return service.CreateShareLinkParams{UserID: ownerID, Token: uuid.Must(uuid.NewV7()).String(), OutfitID: &outfit.ID}
			},
		},
		{
			name: "collection link",
			link: func(t *testing.T, ctx context.Context, pool *pgxpool.Pool, ownerID uuid.UUID) service.CreateShareLinkParams {
				c, err := store.NewCollectionStore(pool).CreateCollection(ctx, service.CollectionWrite{UserID: ownerID, Name: "Capsule"})
				require.NoError(t, err)
				return service.CreateShareLinkParams{UserID: ownerID, Token: uuid.Must(uuid.NewV7()).String(), CollectionID: &c.ID}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool := gothreadstest.NewDB(t)
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			images := newShareS3Client(t, logger)
			shareStore := store.NewShareStore(db.New(pool))
			ownerID, strangerID := createUser(t, pool), createUser(t, pool)
			ownerCtx := authContext(t.Context(), ownerID)
			link, err := shareStore.CreateShareLink(ownerCtx, tt.link(t, ownerCtx, pool, ownerID))
			require.NoError(t, err)

			cardKey := fmt.Sprintf("og/%s/%s/v1.png", ownerID, uuid.Must(uuid.NewV7()))
			strangerKey := fmt.Sprintf("og/%s/%s/v1.png", strangerID, uuid.Must(uuid.NewV7()))
			for _, key := range []string{cardKey, strangerKey} {
				require.NoError(t, images.PutImage(t.Context(), key, []byte("png"), "image/png"))
			}
			cards := ogcard.NewService(ogcard.NewServiceInput{Logger: logger, Store: images})
			shares := service.NewShareService(shareStore).WithOGCards(cards, logger)

			require.NoError(t, shares.RevokeShareLink(ownerCtx, link.ID))

			_, _, err = images.GetImage(t.Context(), cardKey)
			require.ErrorIs(t, err, service.ErrNotFound)
			_, _, err = images.GetImage(t.Context(), strangerKey)
			assert.NoError(t, err, "other owners' cards survive")
		})
	}
}

func newShareS3Client(t *testing.T, logger *slog.Logger) *s3.S3Client {
	t.Helper()
	gothreadstest.SetTestEnvDefaults()

	conf, err := config.LoadConfig(t.Context())
	require.NoError(t, err)
	client, err := s3.NewS3Client(conf.S3, logger)
	require.NoError(t, err)
	require.NoError(t, client.EnsureBucket(t.Context()))
	return client
}
