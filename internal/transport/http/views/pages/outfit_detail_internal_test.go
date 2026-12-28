package pages

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitOutfitStatusLine(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	clean := service.Item{Name: "Chinos", Laundry: service.Laundry{Threshold: 4, WearsSinceWash: 1}}
	due := service.Item{Name: "White Tee", Laundry: service.Laundry{Threshold: 1, WearsSinceWash: 1}}
	inWash := service.Item{Name: "Oxford Shirt", InWash: true}
	lastWear := service.Item{Name: "Grey Tee", Laundry: service.Laundry{Threshold: 2, WearsSinceWash: 2, LastWorn: today}}

	tests := []struct {
		name   string
		outfit service.Outfit
		want   string
	}{
		{name: "empty and never worn", want: "Never worn"},
		{name: "never worn with mixed laundry", outfit: service.Outfit{Items: []service.Item{clean, due, inWash, clean}}, want: "Never worn · 4 pieces · all clean except 2"},
		{name: "all clean", outfit: service.Outfit{Items: []service.Item{clean, clean}}, want: "Never worn · 2 pieces · all clean"},
		{name: "one piece that needs a wash", outfit: service.Outfit{Items: []service.Item{due}}, want: "Never worn · 1 piece · needs a wash"},
		{name: "every piece needs a wash", outfit: service.Outfit{Items: []service.Item{due, inWash}}, want: "Never worn · 2 pieces · all need a wash"},
		{name: "worn before", outfit: service.Outfit{WornCount: 3, LastWorn: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), Items: []service.Item{clean}}, want: "Last worn 2 Dec · 3× · 1 piece · all clean"},
		{name: "worn today", outfit: service.Outfit{WornCount: 1, LastWorn: today, Items: []service.Item{clean}}, want: "Worn today · 1× · 1 piece · all clean"},
		{name: "last allowed wear is today", outfit: service.Outfit{WornCount: 2, LastWorn: today, Items: []service.Item{lastWear}}, want: "Worn today · 2× · 1 piece · all clean"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, outfitStatusLine(tt.outfit, today))
		})
	}
}

func TestUnitOutfitNudge(t *testing.T) {
	t.Parallel()

	yes := true
	tee := service.Item{Name: "White Crew Tee", Category: "Tops"}
	poncho := service.Item{Name: "Cream Knit Poncho", Category: "Outerwear", OuterwearType: "Poncho"}
	raincoat := service.Item{Name: "Navy Raincoat", Category: "Outerwear", OuterwearType: "Raincoat"}
	scarf := service.Item{Name: "Wool Scarf", Category: "Accessories", AccessoryType: "Scarf"}
	markedOutdoor := service.Item{Name: "Waxed Overshirt", Category: "Tops", OutdoorLayer: &yes}
	washing := service.Item{Name: "Oxford Shirt", Category: "Tops", InWash: true}
	repairing := service.Item{Name: "Brown Boots", Category: "Shoes", AtRepair: true}
	rain := &service.Weather{Code: 63, TempMax: 8}
	dry := &service.Weather{Code: 0, TempMax: 14}

	tests := []struct {
		name         string
		items        []service.Item
		weather      *service.Weather
		want         string
		needsWeather bool
	}{
		{name: "nothing to say without pieces", weather: rain},
		{name: "a piece in the wash", items: []service.Item{tee, washing}, weather: rain, want: "🧺 Oxford Shirt is in the wash"},
		{name: "a piece at repair", items: []service.Item{repairing, tee}, want: "🧵 Brown Boots is at repair"},
		{name: "several pieces away name the first", items: []service.Item{washing, repairing}, want: "🧺 Oxford Shirt is in the wash, plus 1 more piece away"},
		{name: "rain soaks a piece that is not an outdoor layer", items: []service.Item{tee, poncho}, weather: rain, want: "🌧️ 8° today: the Cream Knit Poncho will get wet", needsWeather: true},
		{name: "rain with no outer piece at all", items: []service.Item{tee}, weather: rain, want: "🌧️ 8° today: nothing here keeps the rain off", needsWeather: true},
		{name: "a raincoat covers it", items: []service.Item{tee, poncho, raincoat}, weather: rain},
		{name: "an outdoor accessory counts", items: []service.Item{tee, scarf}, weather: rain},
		{name: "an item marked as an outdoor layer counts", items: []service.Item{tee, markedOutdoor}, weather: rain},
		{name: "dry day says nothing", items: []service.Item{tee, poncho}, weather: dry, needsWeather: true},
		{name: "no weather says nothing", items: []service.Item{tee, poncho}, needsWeather: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, outfitNudge(tt.items, tt.weather))
			assert.Equal(t, tt.needsWeather, OutfitNeedsWeather(tt.items))
		})
	}
}

func TestUnitOutfitPrimaryState(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	otherID := uuid.Must(uuid.NewV7())
	tee := service.Item{Name: "White Crew Tee"}
	washing := service.Item{Name: "Oxford Shirt", InWash: true}
	repairing := service.Item{Name: "Brown Boots", AtRepair: true}
	wornToday := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: outfitID, Status: service.OutfitDayWorn}
	plannedToday := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: outfitID, Status: service.OutfitDayPlanned}
	plannedSoon := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, 5), OutfitID: outfitID, Status: service.OutfitDayPlanned}
	plannedLater := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, 9), OutfitID: outfitID, Status: service.OutfitDayPlanned}
	otherOutfit := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: otherID, Status: service.OutfitDayWorn}
	pastPlan := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, -1), OutfitID: outfitID, Status: service.OutfitDayPlanned}

	tests := []struct {
		name      string
		items     []service.Item
		entries   []service.OutfitDay
		want      outfitWearState
		wantEntry uuid.UUID
		wantAway  int
	}{
		{name: "nothing on the calendar means wear today", items: []service.Item{tee}, want: wearStateWear},
		{name: "worn today shows the receipt", items: []service.Item{tee}, entries: []service.OutfitDay{plannedSoon, wornToday}, want: wearStateWorn, wantEntry: wornToday.ID},
		{name: "worn today wins over a piece in the wash", items: []service.Item{washing}, entries: []service.OutfitDay{wornToday}, want: wearStateWorn, wantEntry: wornToday.ID, wantAway: 1},
		{name: "the earliest plan is the one to move", items: []service.Item{tee}, entries: []service.OutfitDay{plannedLater, plannedSoon}, want: wearStatePlanned, wantEntry: plannedSoon.ID},
		{name: "a plan for today still counts as planned", items: []service.Item{tee}, entries: []service.OutfitDay{plannedToday}, want: wearStatePlanned, wantEntry: plannedToday.ID},
		{name: "planned keeps the away pieces for the swap", items: []service.Item{tee, repairing}, entries: []service.OutfitDay{plannedSoon}, want: wearStatePlanned, wantEntry: plannedSoon.ID, wantAway: 1},
		{name: "a piece in the wash keeps wear today with a swap", items: []service.Item{tee, washing, repairing}, want: wearStateWash, wantAway: 2},
		{name: "another outfit worn today is ignored", items: []service.Item{tee}, entries: []service.OutfitDay{otherOutfit}, want: wearStateWear},
		{name: "an old plan is ignored", items: []service.Item{tee}, entries: []service.OutfitDay{pastPlan}, want: wearStateWear},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := outfitPrimaryState(OutfitDetailInput{Outfit: service.Outfit{ID: outfitID, Items: tt.items}, Today: today, Entries: tt.entries})

			assert.Equal(t, tt.want, got.State)
			assert.Equal(t, tt.wantEntry, got.Entry.ID)
			assert.Len(t, got.Away, tt.wantAway)
		})
	}
}
