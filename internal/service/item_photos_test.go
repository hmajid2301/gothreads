package service_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitItemService_AddItemPhoto(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	isPhotoKey := mock.MatchedBy(func(key string) bool {
		return strings.HasPrefix(key, fmt.Sprintf("items/%s/photos/%s/", userID, itemID))
	})
	dbErr := errors.New("db down")

	tests := []struct {
		name    string
		missing bool
		full    bool
		saveErr error
		cleanup bool
		wantErr error
	}{
		{name: "uploads and saves without background removal"},
		{name: "missing item", missing: true, wantErr: service.ErrItemNotFound},
		{name: "limit reached uploads nothing", full: true, wantErr: service.ErrItemPhotoLimit},
		{name: "concurrent insert hits the limit and cleans up", saveErr: service.ErrNotFound, cleanup: true, wantErr: service.ErrItemPhotoLimit},
		{name: "store failure cleans up the upload", saveErr: dbErr, cleanup: true, wantErr: dbErr},
		{name: "unconfirmed commit keeps the uploaded object", saveErr: service.ErrItemPhotoCommitUnknown, wantErr: service.ErrItemPhotoCommitUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, _, _, _ := newTestItemService(t)
			switch {
			case tt.missing:
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, pgx.ErrNoRows)
			case tt.full:
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID}, make([]db.ListItemPhotosRow, service.MaxItemPhotos))
			default:
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID}, nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isPhotoKey, "image/png").Return(nil)
				store.transactions.EXPECT().CreateItemPhoto(mock.Anything, mock.MatchedBy(func(p service.CreateItemPhotoParams) bool {
					return p.ItemID == itemID && p.MaxPhotos == service.MaxItemPhotos && strings.HasPrefix(p.ImageURL, "/images/items/")
				})).Return(service.ItemPhoto{ID: photoID}, tt.saveErr)
			}
			if tt.cleanup {
				photos.EXPECT().DeleteImage(mock.Anything, isPhotoKey).Return(nil)
			}

			got, err := svc.AddItemPhoto(t.Context(), service.AddItemPhotoInput{UserID: userID, ItemID: itemID, ImageData: testPNG})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, photoID, got.ID)
		})
	}
}

func TestUnitItemService_DeleteItemPhoto(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	params := db.DeleteItemPhotoParams{ItemID: itemID, ID: photoID}

	tests := []struct {
		name    string
		setup   func(*mocks.MockItemQueries, *mocks.MockImageStorage)
		wantErr error
	}{
		{
			name: "deletes row and object",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage) {
				store.EXPECT().DeleteItemPhoto(mock.Anything, params).Return("/images/items/u/photos/x.png", nil)
				photos.EXPECT().DeleteImage(mock.Anything, "items/u/photos/x.png").Return(nil)
			},
		},
		{
			name: "object delete failure is not fatal",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage) {
				store.EXPECT().DeleteItemPhoto(mock.Anything, params).Return("/images/items/u/photos/x.png", nil)
				photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(errors.New("s3 down"))
			},
		},
		{
			name: "missing photo",
			setup: func(store *mocks.MockItemQueries, _ *mocks.MockImageStorage) {
				store.EXPECT().DeleteItemPhoto(mock.Anything, params).Return("", pgx.ErrNoRows)
			},
			wantErr: service.ErrItemNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, _, _, _ := newTestItemService(t)
			tt.setup(store.MockItemQueries, photos)

			err := svc.DeleteItemPhoto(t.Context(), itemID, photoID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitItemService_SetItemPhotoAsCover(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "swaps"},
		{name: "missing photo", storeErr: pgx.ErrNoRows, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().SwapItemPhotoWithCover(mock.Anything, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}).Return("", tt.storeErr)

			err := svc.SetItemPhotoAsCover(t.Context(), itemID, photoID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			assert.NoError(t, err)
		})
	}
}
