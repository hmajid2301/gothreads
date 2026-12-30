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
	entry, unsavedKnit := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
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
		extra       []service.ExportOutfit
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
			wantName:    "Selvedge Jeans + Chelsea Boots",
		},
		{
			name:        "a worn day follows its logged wears, here another copy of the tee",
			day:         service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "worn"},
			wears:       []service.ExportWear{{CalendarEntryID: &entry, ItemID: teeCopy}, {CalendarEntryID: &entry, ItemID: jeans}},
			wantCreated: []uuid.UUID{teeCopy, jeans},
			wantName:    "Grey Tee + Selvedge Jeans",
		},
		{
			name:        "an outfit with an archived piece isn't reused",
			day:         service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{tee, boots}},
			archived:    []uuid.UUID{boots},
			wantCreated: []uuid.UUID{tee, boots},
			wantName:    "White Tee + Chelsea Boots",
		},
		{
			name: "a saved outfit is reused before an unsaved one",
			day:  service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{tee, boots}},
			extra: []service.ExportOutfit{
				{ID: unsavedKnit, Name: "White Tee + Chelsea Boots", Unsaved: true, CreatedAt: time.Now(), Items: []service.ExportOutfitItem{{ItemID: tee}, {ItemID: boots, Position: 1}}},
			},
			wantOutfit: knit,
		},
		{
			name: "an unsaved outfit is reused when no saved one matches",
			day:  service.ExportCalendarDay{ID: entry, Date: "2026-12-17", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{jeans, boots}},
			extra: []service.ExportOutfit{
				{ID: unsavedKnit, Name: "Selvedge Jeans + Chelsea Boots", Unsaved: true, Items: []service.ExportOutfitItem{{ItemID: jeans}, {ItemID: boots, Position: 1}}},
			},
			wantOutfit: unsavedKnit,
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

			e := service.Export{Outfits: append(outfits(), tt.extra...), Calendar: []service.ExportCalendarDay{tt.day}, WearHistory: tt.wears}
			for _, id := range []uuid.UUID{tee, teeCopy, jeans, boots} {
				item := pieceItems(id, map[uuid.UUID]string{tee: "White Tee", teeCopy: "Grey Tee", jeans: "Selvedge Jeans", boots: "Chelsea Boots"})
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
				assert.Len(t, e.Outfits, 2+len(tt.extra))
				return
			}
			require.Len(t, e.Outfits, 3)
			created := e.Outfits[2]
			assert.Equal(t, created.ID, e.Calendar[0].OutfitID)
			assert.Equal(t, tt.wantName, created.Name)
			assert.True(t, created.Unsaved, "an outfit made from a day's pieces is unsaved")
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
		Items:   []service.ExportItem{pieceItems(tee, map[uuid.UUID]string{tee: "White Tee"}), pieceItems(boots, map[uuid.UUID]string{boots: "Chelsea Boots"})},
		Outfits: []service.ExportOutfit{{ID: basics, Name: "Basics", Items: []service.ExportOutfitItem{{ItemID: tee}}}},
		Calendar: []service.ExportCalendarDay{
			{ID: uuid.Must(uuid.NewV7()), Date: "2026-12-20", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{tee, boots}},
			{ID: uuid.Must(uuid.NewV7()), Date: "2026-12-18", OutfitID: basics, Status: "planned", ItemIDs: []uuid.UUID{boots, tee}},
		},
	}

	service.ConvertCalendarPieces(&e)

	require.Len(t, e.Outfits, 2)
	assert.Equal(t, "White Tee + Chelsea Boots", e.Outfits[1].Name, "named after its pieces, with no date")
	assert.Equal(t, e.Outfits[1].ID, e.Calendar[0].OutfitID)
	assert.Equal(t, e.Outfits[1].ID, e.Calendar[1].OutfitID)
}

func pieceItems(id uuid.UUID, names map[uuid.UUID]string) service.ExportItem {
	categories := map[string]string{"White Tee": "Tops", "Grey Tee": "Tops", "Selvedge Jeans": "Bottoms", "Chelsea Boots": "Shoes"}
	return service.ExportItem{ID: id, Name: names[id], Category: categories[names[id]]}
}
