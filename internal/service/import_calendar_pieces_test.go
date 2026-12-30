package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitConvertCalendarPieces(t *testing.T) {
	t.Parallel()

	tee, teeCopy, jeans, boots := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	basics, knit := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	entry := uuid.Must(uuid.NewV7())
	outfits := func() []service.ExportOutfit {
		return []service.ExportOutfit{
			{ID: basics, Name: "Basics", Tags: []string{"weekend"}, Seasons: []string{"autumn"}, Items: []service.ExportOutfitItem{{ItemID: tee, Position: 0}, {ItemID: jeans, Position: 1}}},
			{ID: knit, Name: "Boots Day", Items: []service.ExportOutfitItem{{ItemID: tee, Position: 0}, {ItemID: boots, Position: 1}}},
		}
	}

	tests := []struct {
		name        string
		day         service.ExportCalendarDay
		wears       []service.ExportWear
		archived    []uuid.UUID
		wantOutfit  uuid.UUID
		wantCreated []uuid.UUID
		wantName    string
	}{
		{
			name:       "a day matching its outfit stays",
			day:        service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{jeans, tee}},
			wantOutfit: basics,
		},
		{
			name:       "a planned swap matching another outfit reuses it",
			day:        service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{tee, boots}},
			wantOutfit: knit,
		},
		{
			name:        "a planned swap without a match gets a new outfit",
			day:         service.ExportCalendarDay{ID: entry, Date: "2026-12-02", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{jeans, boots}},
			wantCreated: []uuid.UUID{jeans, boots},
			wantName:    "Basics (2 Dec)",
		},
		{
			name:        "a worn day follows its logged wears, here another copy of the tee",
			day:         service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "worn"},
			wears:       []service.ExportWear{{CalendarEntryID: &entry, ItemID: teeCopy}, {CalendarEntryID: &entry, ItemID: jeans}},
			wantCreated: []uuid.UUID{teeCopy, jeans},
			wantName:    "Basics (17 Dec)",
		},
		{
			name:        "an outfit with an archived piece isn't reused",
			day:         service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{tee, boots}},
			archived:    []uuid.UUID{boots},
			wantCreated: []uuid.UUID{tee, boots},
			wantName:    "Basics (17 Dec)",
		},
		{
			name:       "a worn day with nothing logged keeps its outfit",
			day:        service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "worn"},
			wantOutfit: basics,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			e := service.Export{Outfits: outfits(), Calendar: []service.ExportCalendarDay{tt.day}, WearHistory: tt.wears}
			for _, id := range []uuid.UUID{tee, teeCopy, jeans, boots} {
				item := service.ExportItem{ID: id}
				for _, a := range tt.archived {
					if a == id {
						now := time.Now()
						item.ArchivedAt = &now
					}
				}
				e.Items = append(e.Items, item)
			}

			service.ConvertCalendarPieces(&e)

			assert.Empty(t, e.Calendar[0].ItemIDs, "per-day pieces are gone")
			if tt.wantCreated == nil {
				assert.Equal(t, tt.wantOutfit, e.Calendar[0].OutfitID)
				assert.Len(t, e.Outfits, 2)
				return
			}
			require.Len(t, e.Outfits, 3)
			created := e.Outfits[2]
			assert.Equal(t, created.ID, e.Calendar[0].OutfitID)
			assert.Equal(t, tt.wantName, created.Name)
			assert.Equal(t, []string{"weekend"}, created.Tags)
			assert.Equal(t, []string{"autumn"}, created.Seasons)
			got := make([]uuid.UUID, len(created.Items))
			for i, it := range created.Items {
				got[i] = it.ItemID
				assert.Equal(t, i, it.Position)
			}
			assert.ElementsMatch(t, tt.wantCreated, got)
		})
	}
}

func TestUnitConvertCalendarPiecesSharesOneOutfitPerSet(t *testing.T) {
	t.Parallel()

	tee, boots := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	basics := uuid.Must(uuid.NewV7())
	e := service.Export{
		Items:   []service.ExportItem{{ID: tee}, {ID: boots}},
		Outfits: []service.ExportOutfit{{ID: basics, Name: "Basics", Items: []service.ExportOutfitItem{{ItemID: tee}}}},
		Calendar: []service.ExportCalendarDay{
			{ID: uuid.Must(uuid.NewV7()), Date: "2026-12-20", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{tee, boots}},
			{ID: uuid.Must(uuid.NewV7()), Date: "2026-12-18", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{boots, tee}},
		},
	}

	service.ConvertCalendarPieces(&e)

	require.Len(t, e.Outfits, 2)
	assert.Equal(t, "Basics (18 Dec)", e.Outfits[1].Name, "named after the earliest day")
	assert.Equal(t, e.Outfits[1].ID, e.Calendar[0].OutfitID)
	assert.Equal(t, e.Outfits[1].ID, e.Calendar[1].OutfitID)
}
