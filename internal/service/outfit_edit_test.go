package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitOutfitService_EditOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tee, boots := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	days := []time.Time{time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)}

	tests := []struct {
		name      string
		synced    service.OutfitWornSync
		editErr   error
		wantDays  []time.Time
		wantPrior []uuid.UUID
		wantErr   error
	}{
		{name: "reports the worn days it updated and the previous pieces", synced: service.OutfitWornSync{PreviousItemIDs: []uuid.UUID{tee}, Days: days}, wantDays: days, wantPrior: []uuid.UUID{tee}},
		{name: "no worn days", synced: service.OutfitWornSync{PreviousItemIDs: []uuid.UUID{tee}}, wantPrior: []uuid.UUID{tee}},
		{name: "missing outfit", editErr: service.ErrNotFound, wantErr: service.ErrOutfitNotFound},
		{name: "store failure", editErr: assert.AnError, wantErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			editor := mocks.NewMockOutfitEditor(t)
			svc.WithEditor(editor)
			editor.EXPECT().EditOutfit(mock.Anything, mock.MatchedBy(func(p db.UpdateOutfitParams) bool {
				return p.ID == outfitID && len(p.ItemIds) == 2 && !p.OnlyDraft
			})).Return(db.UpdateOutfitRow{ID: outfitID, Name: "Navy Errands"}, tt.synced, tt.editErr)
			if tt.wantErr == nil {
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return(nil, nil)
				store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)
			}

			got, err := svc.EditOutfit(t.Context(), outfitID, service.CreateOutfitInput{Name: "Navy Errands", ItemIDs: []uuid.UUID{tee, boots}})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, outfitID, got.Outfit.ID)
			assert.Equal(t, tt.wantDays, got.WornDays)
			assert.Equal(t, tt.wantPrior, got.PreviousItemIDs)
		})
	}
}

func TestUnitOutfitService_RestoreOutfitItems(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tee, jeans := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		items     []uuid.UUID
		wantStore []uuid.UUID
		storeErr  error
		wantErr   error
	}{
		{name: "puts the pieces back", items: []uuid.UUID{tee, jeans}, wantStore: []uuid.UUID{tee, jeans}},
		{name: "drops nil and repeated ids", items: []uuid.UUID{tee, uuid.Nil, tee, jeans}, wantStore: []uuid.UUID{tee, jeans}},
		{name: "nothing to restore", items: []uuid.UUID{uuid.Nil}, wantErr: service.ErrInvalidOutfit},
		{name: "missing outfit or piece", items: []uuid.UUID{tee}, wantStore: []uuid.UUID{tee}, storeErr: service.ErrNotFound, wantErr: service.ErrOutfitNotFound},
		{name: "store failure", items: []uuid.UUID{tee}, wantStore: []uuid.UUID{tee}, storeErr: assert.AnError, wantErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, _, _, _ := newTestOutfitService(t)
			editor := mocks.NewMockOutfitEditor(t)
			svc.WithEditor(editor)
			if tt.wantStore != nil {
				editor.EXPECT().RestoreOutfitItems(mock.Anything, service.RestoreOutfitItemsInput{OutfitID: outfitID, ItemIDs: tt.wantStore}).
					Return(service.OutfitWornSync{Days: []time.Time{day}}, tt.storeErr)
			}

			got, err := svc.RestoreOutfitItems(t.Context(), service.RestoreOutfitItemsInput{OutfitID: outfitID, ItemIDs: tt.items})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []time.Time{day}, got.Days)
		})
	}
}
