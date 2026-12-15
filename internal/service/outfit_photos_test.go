package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitOutfitService_CreateOutfitPhoto(t *testing.T) {
	t.Parallel()
	userID := uuid.Must(uuid.FromString("01934f55-3200-7000-8000-000000000001"))
	outfitID := uuid.Must(uuid.FromString("01934f55-3200-7000-8000-000000000002"))
	photoID := uuid.Must(uuid.FromString("01934f55-3200-7000-8000-000000000003"))
	createdAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		dbErr   error
		wantErr error
	}{
		{name: "returns saved photo"},
		{name: "RLS denial cleans up upload", dbErr: &pgconn.PgError{Code: "42501"}, wantErr: service.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, queries, _, _, _ := newTestOutfitService(t)
			photos := mocks.NewMockImageStorage(t)
			svc.WithPhotoStorage(photos)

			var key string
			photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.Anything, "image/png").Run(
				func(_ context.Context, _ uuid.UUID, _ []byte, uploadedKey, _ string) { key = uploadedKey },
			).Return(nil).Once()
			queries.EXPECT().CreateOutfitPhoto(mock.Anything, mock.Anything).RunAndReturn(
				func(_ context.Context, params db.CreateOutfitPhotoParams) (db.CreateOutfitPhotoRow, error) {
					require.NotEmpty(t, key)
					assert.Equal(t, outfitID, params.OutfitID)
					assert.Equal(t, fmt.Sprintf("/images/%s", key), params.ImageUrl)
					if tt.dbErr != nil {
						return db.CreateOutfitPhotoRow{}, tt.dbErr
					}
					return db.CreateOutfitPhotoRow{ID: photoID, ImageUrl: params.ImageUrl, CreatedAt: pgtype.Timestamptz{Time: createdAt, Valid: true}}, nil
				},
			).Once()
			if tt.wantErr != nil {
				photos.EXPECT().DeleteImage(mock.Anything, mock.MatchedBy(func(deletedKey string) bool { return deletedKey == key })).Return(nil).Once()
			}

			got, err := svc.CreateOutfitPhoto(t.Context(), userID, outfitID, testPNG)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, service.OutfitPhoto{ID: photoID, ImageURL: fmt.Sprintf("/images/%s", key), CreatedAt: createdAt}, got)
		})
	}
}
