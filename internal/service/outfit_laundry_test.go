package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitOutfitItemLaundryThreshold(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		item      db.Item
		threshold int32
		inherited bool
		want      int
	}{
		{
			name:      "a tee inherits the account default",
			item:      db.Item{Name: "Tee", Category: "Tops"},
			threshold: 5, inherited: true,
			want: 5,
		},
		{
			name:      "shoes without a threshold never need a wash",
			item:      db.Item{Name: "Boots", Category: "Shoes"},
			threshold: 5, inherited: true,
			want: service.NeverWashThreshold,
		},
		{
			name:      "a leather jacket without a threshold never needs a wash",
			item:      db.Item{Name: "Jacket", Category: "Outerwear", Materials: []byte(`[{"name":"Lambskin leather"}]`)},
			threshold: 5, inherited: true,
			want: service.NeverWashThreshold,
		},
		{
			name:      "a category threshold on shoes is kept",
			item:      db.Item{Name: "Trainers", Category: "Shoes"},
			threshold: 10, inherited: false,
			want: 10,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			outfitID := uuid.Must(uuid.NewV7())
			tt.item.ID = uuid.Must(uuid.NewV7())

			t.Run("list", func(t *testing.T) {
				t.Parallel()

				svc, store, _, _, _ := newTestOutfitService(t)
				store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{{ID: outfitID, Name: "Look"}}, nil)
				store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{outfitID}).Return([]db.ListOutfitItemsByOutfitRow{
					{OutfitID: outfitID, Item: tt.item, LaundryThreshold: tt.threshold, LaundryInherited: tt.inherited},
				}, nil)
				store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
				store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
				store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)

				got, err := svc.ListOutfits(t.Context())
				require.NoError(t, err)

				require.Len(t, got, 1)
				require.Len(t, got[0].Items, 1)
				assert.Equal(t, tt.want, got[0].Items[0].Laundry.Threshold)
			})

			t.Run("detail", func(t *testing.T) {
				t.Parallel()

				svc, store, _, _, _ := newTestOutfitService(t)
				store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{ID: outfitID, Name: "Look"}, nil)
				store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{
					{Item: tt.item, LaundryThreshold: tt.threshold, LaundryInherited: tt.inherited},
				}, nil)
				store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)
				store.EXPECT().LatestOutfitPhoto(mock.Anything, outfitID).Return("", nil)
				store.EXPECT().ListOutfitPhotos(mock.Anything, outfitID).Return(nil, nil)
				store.EXPECT().GetOutfitWearStats(mock.Anything, outfitID).Return(db.GetOutfitWearStatsRow{}, nil)
				store.EXPECT().ListOutfitWornDates(mock.Anything, outfitID).Return(nil, nil)
				store.EXPECT().ListOutfitOccasionCounts(mock.Anything, outfitID).Return(nil, nil)

				got, err := svc.GetOutfit(t.Context(), outfitID)
				require.NoError(t, err)

				require.Len(t, got.Items, 1)
				assert.Equal(t, tt.want, got.Items[0].Laundry.Threshold)
			})
		})
	}
}
