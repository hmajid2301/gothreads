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
		name       string
		missing    bool
		full       bool
		noCover    bool
		rembgFails bool
		saveErr    error
		wantErr    error
	}{
		{name: "uploads and saves with the background removed"},
		{name: "first photo on an item without a cover becomes the cover", noCover: true},
		{name: "keeps the original when background removal fails", rembgFails: true},
		{name: "missing item", missing: true, wantErr: service.ErrItemNotFound},
		{name: "limit reached uploads nothing", full: true, wantErr: service.ErrItemPhotoLimit},
		{name: "concurrent insert hits the limit and leaves cleanup to the worker", saveErr: service.ErrNotFound, wantErr: service.ErrItemPhotoLimit},
		{name: "store failure leaves cleanup to the worker", saveErr: dbErr, wantErr: dbErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, rembg, _, _ := newTestItemService(t)
			switch {
			case tt.missing:
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, pgx.ErrNoRows)
			case tt.full:
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID}, make([]db.ListItemPhotosRow, service.MaxItemPhotos))
			default:
				cover := itemPtr("/images/cover.png")
				if tt.noCover {
					cover = nil
					store.EXPECT().SwapItemPhotoWithCover(mock.Anything, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}).Return("", nil)
				}
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID, ImageUrl: cover}, nil)
				if tt.rembgFails {
					rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return(nil, errors.New("rembg down"))
				} else {
					rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
				}
				store.transactions.EXPECT().RecordReplacementImage(mock.Anything, isPhotoKey).Return(nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isPhotoKey, "image/png").Return(nil)
				store.transactions.EXPECT().CreateItemPhoto(mock.Anything, mock.MatchedBy(func(p service.CreateItemPhotoParams) bool {
					return p.ItemID == itemID && p.MaxPhotos == service.MaxItemPhotos && strings.HasPrefix(p.UploadKey, "items/")
				})).Return(service.ItemPhoto{ID: photoID}, tt.saveErr)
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
	params := service.DeleteItemPhotoInput{ItemID: itemID, PhotoID: photoID}
	dbErr := errors.New("db down")
	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "retires photo in the store transaction"},
		{name: "missing photo", storeErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
		{name: "store failure", storeErr: dbErr, wantErr: dbErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.transactions.EXPECT().DeleteItemPhoto(mock.Anything, params).Return(tt.storeErr)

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
