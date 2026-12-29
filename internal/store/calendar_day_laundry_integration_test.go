package store_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationWearStore_ListOutfitDaysCarriesLaundry(t *testing.T) {
	t.Parallel()

	two := 2
	tests := []struct {
		name          string
		input         service.CreateItemInput
		wears         int
		wantThreshold int
		wantAtLimit   bool
	}{
		{
			name:  "own threshold reached",
			input: service.CreateItemInput{Name: "Grey Tee", Category: "Tops", LaundryThreshold: &two, Materials: []service.Material{{Name: "Cotton"}}},
			wears: 2, wantThreshold: 2, wantAtLimit: true,
		},
		{
			name:  "inherits the account threshold",
			input: service.CreateItemInput{Name: "Tan Suede Trainers", Category: "Shoes", Materials: []service.Material{{Name: "Suede"}}},
			wears: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			item, err := env.items.CreateItem(ctx, userID, tt.input)
			require.NoError(t, err)
			outfit := createOutfitWith(t, ctx, db.New(env.pool), userID, "Errands", item.ID)
			first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			for i := range tt.wears {
				_, err := env.wear.SetOutfitDay(ctx, worn(first.AddDate(0, 0, i), outfit.ID))
				require.NoError(t, err)
			}
			planned := first.AddDate(0, 0, 10)
			_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: planned, OutfitID: outfit.ID, Status: service.OutfitDayPlanned})
			require.NoError(t, err)

			days, err := env.wear.ListOutfitDays(ctx, planned, planned)
			require.NoError(t, err)
			wardrobe, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)

			require.Len(t, days, 1)
			require.Len(t, days[0].Items, 1)
			got := days[0].Items[0]
			assert.Equal(t, tt.wears, got.Laundry.WearsSinceWash)
			assert.Equal(t, wardrobe.Laundry.Threshold, got.Laundry.Threshold)
			if tt.wantThreshold > 0 {
				assert.Equal(t, tt.wantThreshold, got.Laundry.Threshold)
			}
			assert.Equal(t, tt.wantAtLimit, got.Laundry.AtLimit())
			assert.Equal(t, tt.input.Materials, got.Materials)
		})
	}
}

const accountLaundryThreshold = 5
