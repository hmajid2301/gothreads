package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitSuggestOutfits(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

	outfit := func(name string, lastWorn time.Time, items ...service.Item) service.Outfit {
		return service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: name, LastWorn: lastWorn, Items: items}
	}
	shoes := func(name string) service.Item {
		return service.Item{Category: "Shoes", Name: name}
	}
	outerwear := service.Item{Category: "Outerwear", Name: "Parka"}

	tests := []struct {
		name         string
		outfits      []service.Outfit
		precipChance int
		limit        int
		wantNames    []string
		wantReasons  []string
	}{
		{
			name:         "zero limit returns nothing",
			outfits:      []service.Outfit{outfit("A", time.Time{})},
			precipChance: 0,
			limit:        0,
			wantNames:    nil,
		},
		{
			name: "sorts never worn first then oldest last worn with reasons",
			outfits: []service.Outfit{
				outfit("Recent", day.AddDate(0, 0, -2)),
				outfit("Never", time.Time{}),
				outfit("Old", day.AddDate(0, 0, -44)),
			},
			precipChance: 0,
			limit:        3,
			wantNames:    []string{"Never", "Old", "Recent"},
			wantReasons:  []string{"Never worn", "Last worn 44 days ago", "Last worn 2 days ago"},
		},
		{
			name: "promotes rain-ready outfit to front when rain is likely",
			outfits: []service.Outfit{
				outfit("Recent", day.AddDate(0, 0, -1)),
				outfit("Never", time.Time{}),
				outfit("Boots", day.AddDate(0, 0, -10), shoes("Chelsea Boots")),
			},
			precipChance: 60,
			limit:        3,
			wantNames:    []string{"Boots", "Never", "Recent"},
			wantReasons:  []string{"Has boots, for rain", "Never worn", "Last worn 1 days ago"},
		},
		{
			name: "promotes outer-layer outfit when no boots",
			outfits: []service.Outfit{
				outfit("Recent", day.AddDate(0, 0, -1)),
				outfit("Parka", day.AddDate(0, 0, -5), outerwear),
			},
			precipChance: 80,
			limit:        2,
			wantNames:    []string{"Parka", "Recent"},
			wantReasons:  []string{"Has an outer layer, for rain", "Last worn 1 days ago"},
		},
		{
			name: "outfits with a piece due a wash drop back",
			outfits: []service.Outfit{
				outfit("Due", time.Time{}, service.Item{Category: "Tops", Name: "Grey tee", Laundry: service.Laundry{WearsSinceWash: 5, Threshold: 5}}),
				outfit("Fresh", day.AddDate(0, 0, -3)),
			},
			limit:       2,
			wantNames:   []string{"Fresh", "Due"},
			wantReasons: []string{"Last worn 3 days ago", "Never worn"},
		},
		{
			name: "rain-shy shoes drop back when rain is likely",
			outfits: []service.Outfit{
				outfit("Trainers", time.Time{}, shoes("White Court Sneakers")),
				outfit("Loafers", day.AddDate(0, 0, -3), shoes("Black Loafers")),
			},
			precipChance: 70,
			limit:        2,
			wantNames:    []string{"Loafers", "Trainers"},
			wantReasons:  []string{"Last worn 3 days ago", "Never worn"},
		},
		{
			name: "a coat with trainers is not promoted for rain",
			outfits: []service.Outfit{
				outfit("Parka and trainers", day.AddDate(0, 0, -9), outerwear, shoes("Grey Runners")),
				outfit("Recent", day.AddDate(0, 0, -1)),
			},
			precipChance: 80,
			limit:        2,
			wantNames:    []string{"Recent", "Parka and trainers"},
			wantReasons:  []string{"Last worn 1 days ago", "Last worn 9 days ago"},
		},
		{
			name: "rain-shy shoes keep their place on a dry day",
			outfits: []service.Outfit{
				outfit("Trainers", time.Time{}, shoes("White Court Sneakers")),
				outfit("Loafers", day.AddDate(0, 0, -3), shoes("Black Loafers")),
			},
			limit:       2,
			wantNames:   []string{"Trainers", "Loafers"},
			wantReasons: []string{"Never worn", "Last worn 3 days ago"},
		},
		{
			name: "truncates to the limit",
			outfits: []service.Outfit{
				outfit("A", time.Time{}),
				outfit("B", day.AddDate(0, 0, -3)),
				outfit("C", day.AddDate(0, 0, -5)),
			},
			precipChance: 0,
			limit:        2,
			wantNames:    []string{"A", "C"},
			wantReasons:  []string{"Never worn", "Last worn 5 days ago"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.SuggestOutfits(tt.outfits, day, tt.precipChance, tt.limit)

			require.Len(t, got, len(tt.wantNames))
			for i := range tt.wantNames {
				assert.Equal(t, tt.wantNames[i], got[i].Outfit.Name)
				assert.Equal(t, tt.wantReasons[i], got[i].Reason)
			}
		})
	}
}

func TestUnitOutfitService_SuggestForDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

	t.Run("returns suggestions with reasons", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		never := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Never"}
		old := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Old"}

		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{}).Return([]db.Outfit{never, old}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{never.ID, old.ID}).Return(nil, nil)
		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{never.ID, old.ID}).Return(nil, nil)
		store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{never.ID, old.ID}).Return(nil, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return([]db.ListOutfitWearStatsRow{
			{OutfitID: old.ID, WornCount: 1, LastWorn: pgtype.Date{Time: day.AddDate(0, 0, -44), Valid: true}},
		}, nil)

		got, err := svc.SuggestForDay(t.Context(), day, 0, 3)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, "Never", got[0].Outfit.Name)
		assert.Equal(t, "Never worn", got[0].Reason)
		assert.Equal(t, "Old", got[1].Outfit.Name)
		assert.Equal(t, "Last worn 44 days ago", got[1].Reason)
	})

	t.Run("returns an error when listing outfits fails", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		store.EXPECT().ListOutfits(mock.Anything, mock.Anything).Return(nil, assert.AnError)

		_, err := svc.SuggestForDay(t.Context(), day, 0, 3)
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("a collection limits the candidates", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		collectionID := uuid.Must(uuid.NewV7())
		capsule := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Capsule look"}

		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{CollectionID: uuid.NullUUID{UUID: collectionID, Valid: true}}).Return([]db.Outfit{capsule}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{capsule.ID}).Return(nil, nil)
		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{capsule.ID}).Return(nil, nil)
		store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{capsule.ID}).Return(nil, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)

		got, err := svc.SuggestSavedForDay(t.Context(), service.SuggestForDayInput{Day: day, Limit: 3, CollectionID: &collectionID})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "Capsule look", got[0].Outfit.Name)
	})
}
