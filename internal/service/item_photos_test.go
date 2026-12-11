package service_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitItemService_AddItemPhoto(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	isPhotoKey := mock.MatchedBy(func(key string) bool {
		return strings.HasPrefix(key, fmt.Sprintf("items/%s/photos/%s/", userID, itemID))
	})
	full := make([]service.ItemPhoto, service.MaxItemPhotos)

	tests := []struct {
		name    string
		setup   func(*mocks.MockItemStore, *mocks.MockImageStorage)
		wantErr error
	}{
		{
			name: "uploads and saves without background removal",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID}, nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isPhotoKey, "image/png").Return(nil)
				store.EXPECT().CreateItemPhoto(mock.Anything, mock.MatchedBy(func(p service.CreateItemPhotoParams) bool {
					return p.ItemID == itemID && p.MaxPhotos == service.MaxItemPhotos && strings.HasPrefix(p.ImageURL, "/images/items/")
				})).Return(service.ItemPhoto{ID: uuid.Must(uuid.NewV7())}, nil)
			},
		},
		{
			name: "missing item",
			setup: func(store *mocks.MockItemStore, _ *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrNotFound)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name: "limit reached uploads nothing",
			setup: func(store *mocks.MockItemStore, _ *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Photos: full}, nil)
			},
			wantErr: service.ErrItemPhotoLimit,
		},
		{
			name: "concurrent insert hits the limit and cleans up",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID}, nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isPhotoKey, "image/png").Return(nil)
				store.EXPECT().CreateItemPhoto(mock.Anything, mock.Anything).Return(service.ItemPhoto{}, service.ErrNotFound)
				photos.EXPECT().DeleteImage(mock.Anything, isPhotoKey).Return(nil)
			},
			wantErr: service.ErrItemPhotoLimit,
		},
		{
			name: "store failure cleans up the upload",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID}, nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isPhotoKey, "image/png").Return(nil)
				store.EXPECT().CreateItemPhoto(mock.Anything, mock.Anything).Return(service.ItemPhoto{}, errors.New("db down"))
				photos.EXPECT().DeleteImage(mock.Anything, isPhotoKey).Return(nil)
			},
			wantErr: errAny,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, _, _, _ := newTestItemService(t)
			tt.setup(store, photos)

			_, err := svc.AddItemPhoto(t.Context(), service.AddItemPhotoInput{UserID: userID, ItemID: itemID, ImageData: testPNG})

			switch {
			case tt.wantErr == errAny:
				require.Error(t, err)
			case tt.wantErr != nil:
				require.ErrorIs(t, err, tt.wantErr)
			default:
				require.NoError(t, err)
			}
		})
	}
}

func TestUnitItemService_DeleteItemPhoto(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		setup   func(*mocks.MockItemStore, *mocks.MockImageStorage)
		wantErr error
	}{
		{
			name: "deletes row and object",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage) {
				store.EXPECT().DeleteItemPhoto(mock.Anything, itemID, photoID).Return("/images/items/u/photos/x.png", nil)
				photos.EXPECT().DeleteImage(mock.Anything, "items/u/photos/x.png").Return(nil)
			},
		},
		{
			name: "object delete failure is not fatal",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage) {
				store.EXPECT().DeleteItemPhoto(mock.Anything, itemID, photoID).Return("/images/items/u/photos/x.png", nil)
				photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(errors.New("s3 down"))
			},
		},
		{
			name: "missing photo",
			setup: func(store *mocks.MockItemStore, _ *mocks.MockImageStorage) {
				store.EXPECT().DeleteItemPhoto(mock.Anything, itemID, photoID).Return("", service.ErrNotFound)
			},
			wantErr: service.ErrItemNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, _, _, _ := newTestItemService(t)
			tt.setup(store, photos)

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
		{name: "missing photo", storeErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().SwapItemPhotoWithCover(mock.Anything, itemID, photoID).Return(tt.storeErr)

			err := svc.SetItemPhotoAsCover(t.Context(), itemID, photoID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			assert.NoError(t, err)
		})
	}
}

var errAny = errors.New("any error")
