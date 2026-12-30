package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitOGCardsPurgedWhenPhotosGo(t *testing.T) {
	t.Parallel()

	ownerID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-000000000001"))
	outfitID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-0000000000aa"))
	photoID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-0000000000cc"))
	itemID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-0000000000dd"))
	dbErr := errors.New("db down")

	tests := []struct {
		name       string
		purgeErr   error
		wantPurge  bool
		wantErr    error
		deleteErr  error
		deleteFunc func(t *testing.T, ctx context.Context, purger service.OGCardPurger, deleteErr error) error
	}{
		{name: "deleting an outfit purges its owner's cards", deleteFunc: deleteOutfit(outfitID), wantPurge: true},
		{name: "a failed purge doesn't fail the outfit delete", deleteFunc: deleteOutfit(outfitID), wantPurge: true, purgeErr: errors.New("bucket down")},
		{name: "a failed outfit delete keeps the cards", deleteFunc: deleteOutfit(outfitID), deleteErr: dbErr, wantErr: dbErr},
		{name: "deleting an outfit photo purges", deleteFunc: deleteOutfitPhoto(outfitID, photoID), wantPurge: true},
		{name: "a failed outfit photo delete keeps the cards", deleteFunc: deleteOutfitPhoto(outfitID, photoID), deleteErr: dbErr, wantErr: dbErr},
		{name: "deleting an item photo purges", deleteFunc: deleteItemPhoto(itemID, photoID), wantPurge: true},
		{name: "a failed item photo delete keeps the cards", deleteFunc: deleteItemPhoto(itemID, photoID), deleteErr: dbErr, wantErr: dbErr},
		{name: "a photo job that becomes the cover purges", deleteFunc: processItemPhoto(itemID, true), wantPurge: true},
		{name: "a photo job that stays a photo keeps the cards", deleteFunc: processItemPhoto(itemID, false)},
		{name: "making a photo the cover purges", deleteFunc: setItemPhotoAsCover(itemID, photoID), wantPurge: true},
		{name: "a failed cover change keeps the cards", deleteFunc: setItemPhotoAsCover(itemID, photoID), deleteErr: dbErr, wantErr: dbErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := identity.SetInContext(t.Context(), identity.User{UserID: ownerID, IsAuthenticated: true})
			purger := mocks.NewMockOGCardPurger(t)
			if tt.wantPurge {
				purger.EXPECT().PurgeOwner(mock.Anything, ownerID).Return(tt.purgeErr)
			}

			err := tt.deleteFunc(t, ctx, purger, tt.deleteErr)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func deleteOutfit(outfitID uuid.UUID) func(*testing.T, context.Context, service.OGCardPurger, error) error {
	return func(t *testing.T, ctx context.Context, purger service.OGCardPurger, deleteErr error) error {
		svc, store, _, _, _ := newTestOutfitService(t)
		store.EXPECT().DeleteUnwornOutfit(mock.Anything, outfitID).Return(1, deleteErr)
		return svc.WithOGCards(purger).DeleteOutfit(ctx, outfitID)
	}
}

func deleteOutfitPhoto(outfitID, photoID uuid.UUID) func(*testing.T, context.Context, service.OGCardPurger, error) error {
	return func(t *testing.T, ctx context.Context, purger service.OGCardPurger, deleteErr error) error {
		svc, store, _, _, _ := newTestOutfitService(t)
		store.EXPECT().DeleteOutfitPhoto(mock.Anything, db.DeleteOutfitPhotoParams{ID: photoID, OutfitID: outfitID}).Return("/images/outfits/u/p.jpg", deleteErr)
		return svc.WithOGCards(purger).DeleteOutfitPhoto(ctx, outfitID, photoID)
	}
}

func deleteItemPhoto(itemID, photoID uuid.UUID) func(*testing.T, context.Context, service.OGCardPurger, error) error {
	return func(t *testing.T, ctx context.Context, purger service.OGCardPurger, deleteErr error) error {
		svc, store, _, _, _, _, _ := newTestItemService(t)
		store.transactions.EXPECT().DeleteItemPhoto(mock.Anything, service.DeleteItemPhotoInput{ItemID: itemID, PhotoID: photoID}).Return(deleteErr)
		return svc.WithOGCards(purger).DeleteItemPhoto(ctx, itemID, photoID)
	}
}

func processItemPhoto(itemID uuid.UUID, becameCover bool) func(*testing.T, context.Context, service.OGCardPurger, error) error {
	return func(t *testing.T, ctx context.Context, purger service.OGCardPurger, _ error) error {
		svc, store, uploads, photos, _, _, _ := newTestItemService(t)
		jobID := uuid.Must(uuid.NewV7())
		uploads.EXPECT().GetJob(mock.Anything, mock.Anything, jobID).Return(service.JobSnapshot{ID: jobID}, nil)
		uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
		photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
		store.transactions.EXPECT().RecordReplacementImage(mock.Anything, mock.Anything).Return(nil)
		photos.EXPECT().UploadImage(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
		store.transactions.EXPECT().CompleteItemPhotoJob(mock.Anything, mock.Anything).Return(service.CompleteItemPhotoJobResult{BecameCover: becameCover}, nil)
		_, err := svc.WithOGCards(purger).ProcessItemPhoto(ctx, service.ProcessItemPhotoInput{
			JobID: jobID, ItemID: itemID, SourceImageKey: "items/source.png", KeepBackground: true,
		})
		return err
	}
}

func setItemPhotoAsCover(itemID, photoID uuid.UUID) func(*testing.T, context.Context, service.OGCardPurger, error) error {
	return func(t *testing.T, ctx context.Context, purger service.OGCardPurger, swapErr error) error {
		svc, store, _, _, _, _, _ := newTestItemService(t)
		store.EXPECT().SwapItemPhotoWithCover(mock.Anything, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}).Return("", swapErr)
		return svc.WithOGCards(purger).SetItemPhotoAsCover(ctx, itemID, photoID)
	}
}
