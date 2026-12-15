package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitOutfitDrafts(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"}

	tests := []struct {
		name    string
		setup   func(store *mocks.MockOutfitStore, lister *mocks.MockItemLister)
		run     func(svc *service.OutfitService) (service.Outfit, error)
		wantErr error
		check   func(t *testing.T, got service.Outfit)
	}{
		{
			name: "create draft allows empty name and no items",
			setup: func(store *mocks.MockOutfitStore, _ *mocks.MockItemLister) {
				store.EXPECT().CreateOutfit(mock.Anything, mock.MatchedBy(func(p service.CreateOutfitParams) bool {
					return p.IsDraft && p.Name == ""
				})).Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return(nil, nil)
			},
			run: func(svc *service.OutfitService) (service.Outfit, error) {
				return svc.CreateDraft(t.Context(), uuid.Must(uuid.NewV7()), service.CreateOutfitInput{Name: "  "})
			},
			check: func(t *testing.T, got service.Outfit) {
				assert.True(t, got.IsDraft)
			},
		},
		{
			name: "save draft on finished outfit fails",
			setup: func(store *mocks.MockOutfitStore, _ *mocks.MockItemLister) {
				store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID}, nil)
			},
			run: func(svc *service.OutfitService) (service.Outfit, error) {
				return svc.SaveDraft(t.Context(), outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{tee.ID}})
			},
			wantErr: service.ErrOutfitNotDraft,
		},
		{
			name: "save draft keeps empty name and the draft flag",
			setup: func(store *mocks.MockOutfitStore, _ *mocks.MockItemLister) {
				store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
				store.EXPECT().UpdateOutfit(mock.Anything, mock.MatchedBy(func(p service.UpdateOutfitParams) bool {
					return p.OnlyDraft && !p.Publish && p.Name == "" && len(p.ItemIDs) == 1
				})).Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]service.Item{tee}, nil)
			},
			run: func(svc *service.OutfitService) (service.Outfit, error) {
				return svc.SaveDraft(t.Context(), outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{tee.ID}})
			},
			check: func(t *testing.T, got service.Outfit) {
				assert.True(t, got.IsDraft)
				assert.Len(t, got.Items, 1)
			},
		},
		{
			name: "publish draft without items fails",
			setup: func(store *mocks.MockOutfitStore, _ *mocks.MockItemLister) {
				store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
			},
			run: func(svc *service.OutfitService) (service.Outfit, error) {
				return svc.PublishDraft(t.Context(), outfitID, service.CreateOutfitInput{})
			},
			wantErr: service.ErrInvalidOutfit,
		},
		{
			name: "publish finished outfit fails",
			setup: func(store *mocks.MockOutfitStore, _ *mocks.MockItemLister) {
				store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID}, nil)
			},
			run: func(svc *service.OutfitService) (service.Outfit, error) {
				return svc.PublishDraft(t.Context(), outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{tee.ID}})
			},
			wantErr: service.ErrOutfitNotDraft,
		},
		{
			name: "publish draft with empty name applies default name and clears flag",
			setup: func(store *mocks.MockOutfitStore, lister *mocks.MockItemLister) {
				store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
				lister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{jeans.ID, tee.ID}).Return([]service.Item{jeans, tee}, nil)
				store.EXPECT().UpdateOutfit(mock.Anything, mock.MatchedBy(func(p service.UpdateOutfitParams) bool {
					return p.Publish && p.OnlyDraft && p.Name == "Tee + Jeans"
				})).Return(service.Outfit{ID: outfitID, Name: "Tee + Jeans"}, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]service.Item{jeans, tee}, nil)
			},
			run: func(svc *service.OutfitService) (service.Outfit, error) {
				return svc.PublishDraft(t.Context(), outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{jeans.ID, tee.ID}})
			},
			check: func(t *testing.T, got service.Outfit) {
				assert.Equal(t, "Tee + Jeans", got.Name)
				assert.False(t, got.IsDraft)
			},
		},
		{
			name: "missing draft is not found",
			setup: func(store *mocks.MockOutfitStore, _ *mocks.MockItemLister) {
				store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, service.ErrNotFound)
			},
			run: func(svc *service.OutfitService) (service.Outfit, error) {
				return svc.SaveDraft(t.Context(), outfitID, service.CreateOutfitInput{})
			},
			wantErr: service.ErrOutfitNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, store, lister, _, _ := newTestOutfitService(t)
			tt.setup(store, lister)

			got, err := tt.run(svc)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

func TestUnitOutfitService_DeleteDraft(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "deletes draft"},
		{name: "finished or missing outfit is not found", storeErr: service.ErrNotFound, wantErr: service.ErrOutfitNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, store, _, _, _ := newTestOutfitService(t)
			id := uuid.Must(uuid.NewV7())
			store.EXPECT().DeleteOutfitDraft(mock.Anything, id).Return(tt.storeErr)

			err := svc.DeleteDraft(t.Context(), id)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
