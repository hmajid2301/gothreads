package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/outfitformula"
)

func TestUnitBuilderSlot(t *testing.T) {
	t.Parallel()

	yes, no := true, false
	tests := []struct {
		name string
		item service.Item
		want string
	}{
		{name: "tee is a top", item: service.Item{Category: "Tops"}, want: "Tops"},
		{name: "dress fills the top slot", item: service.Item{Category: "Dresses"}, want: "Tops"},
		{name: "jeans", item: service.Item{Category: "Bottoms"}, want: "Bottoms"},
		{name: "boots", item: service.Item{Category: "Shoes"}, want: "Shoes"},
		{name: "blazer stays outerwear", item: service.Item{Category: "Outerwear", OuterwearType: "Blazer"}, want: "Outerwear"},
		{name: "parka is the outdoor layer", item: service.Item{Category: "Outerwear", OuterwearType: "Coat"}, want: ai.OutdoorCategory},
		{name: "jacket opted out of outdoor", item: service.Item{Category: "Outerwear", OuterwearType: "Jacket", OutdoorLayer: &no}, want: "Outerwear"},
		{name: "watch is an accessory", item: service.Item{Category: "Accessories", AccessoryType: "Watch"}, want: "Accessories"},
		{name: "scarf is an outdoor accessory", item: service.Item{Category: "Accessories", AccessoryType: "Scarf"}, want: ai.OutdoorAccessoriesCategory},
		{name: "belt marked outdoor", item: service.Item{Category: "Accessories", AccessoryType: "Belt", OutdoorLayer: &yes}, want: ai.OutdoorAccessoriesCategory},
		{name: "uncategorised goes with accessories", item: service.Item{}, want: "Accessories"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.BuilderSlot(tt.item))
		})
	}
}

func TestUnitBuilderSlotsOrder(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{ai.OutdoorCategory, "Outerwear", "Tops", "Bottoms", "Shoes", "Accessories", ai.OutdoorAccessoriesCategory}, service.BuilderSlots)
}

func TestUnitFilterPickerItems(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops", Color: "White", Formality: "casual"}
	oxford := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", Brand: "Drake's", Color: "Light blue", Formality: "smart"}
	redTee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Red Tee", Category: "Tops", ColorSwatch: "Red", Formality: "casual"}
	dress := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Shirt Dress", Category: "Dresses"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Jeans", Category: "Bottoms", ColorSwatch: "Pink"}
	blazer := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Blazer", Category: "Outerwear", OuterwearType: "Blazer"}
	parka := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Parka", Category: "Outerwear", OuterwearType: "Coat"}
	watch := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Watch", Category: "Accessories", AccessoryType: "Watch"}
	scarf := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Wool Scarf", Category: "Accessories", AccessoryType: "Scarf"}
	loose := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Imported Thing"}
	all := []service.Item{tee, oxford, redTee, dress, jeans, blazer, parka, watch, scarf, loose}

	tests := []struct {
		name   string
		filter service.PickerFilter
		want   []service.Item
	}{
		{name: "tops slot lists tops and dresses", filter: service.PickerFilter{Slot: "Tops"}, want: []service.Item{tee, oxford, redTee, dress}},
		{name: "outerwear lists outdoor coats too", filter: service.PickerFilter{Slot: "Outerwear"}, want: []service.Item{blazer, parka}},
		{name: "outdoor slot lists only outdoor layers", filter: service.PickerFilter{Slot: ai.OutdoorCategory}, want: []service.Item{parka}},
		{name: "accessories lists scarves and uncategorised", filter: service.PickerFilter{Slot: "Accessories"}, want: []service.Item{watch, scarf, loose}},
		{name: "outdoor accessories", filter: service.PickerFilter{Slot: ai.OutdoorAccessoriesCategory}, want: []service.Item{scarf}},
		{name: "unknown slot is empty", filter: service.PickerFilter{Slot: "Hats"}, want: nil},
		{name: "search matches every word", filter: service.PickerFilter{Slot: "Tops", Query: "  drake's  BLUE "}, want: []service.Item{oxford}},
		{name: "formality", filter: service.PickerFilter{Slot: "Tops", Formality: "casual"}, want: []service.Item{tee, redTee}},
		{
			name:   "goes with drops clashes",
			filter: service.PickerFilter{Slot: "Tops", GoesWith: &jeans, Harmonies: outfitformula.EffectiveHarmonies(nil)},
			want:   []service.Item{tee, oxford, dress},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.FilterPickerItems(all, tt.filter))
		})
	}
}

func TestUnitItemSearchText(t *testing.T) {
	t.Parallel()

	item := service.Item{Name: "Overcoat", Category: "Outerwear", OuterwearType: "Coat", Brand: "Private White", Materials: []service.Material{{Name: "Wool"}}}

	assert.Equal(t, "overcoat private white  outerwear  coat  wool", service.ItemSearchText(item))
}

func TestUnitWeather_NeedsOutdoorLayer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		weather service.Weather
		want    bool
	}{
		{name: "mild and dry", weather: service.Weather{Code: 1, TempMin: 14, TempMax: 21}, want: false},
		{name: "cold", weather: service.Weather{Code: 1, TempMin: 3, TempMax: 9}, want: true},
		{name: "wet", weather: service.Weather{Code: 61, TempMin: 14, TempMax: 19}, want: true},
		{name: "rain likely", weather: service.Weather{Code: 3, TempMin: 14, TempMax: 19, PrecipChance: 60}, want: true},
		{name: "cool edge", weather: service.Weather{Code: 1, TempMin: 6, TempMax: 12}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.weather.NeedsOutdoorLayer())
		})
	}
}

func TestUnitPickerAnchor(t *testing.T) {
	t.Parallel()

	tee := service.Item{Name: "Tee", Category: "Tops", ColorSwatch: "White"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms", Color: "Navy"}
	plain := service.Item{Name: "Mystery Shoes", Category: "Shoes"}
	watch := service.Item{Name: "Watch", Category: "Accessories", ColorSwatch: "Black"}

	tests := []struct {
		name     string
		selected []service.Item
		slot     string
		want     string
	}{
		{name: "picks the top when choosing bottoms", selected: []service.Item{jeans, tee}, slot: "Bottoms", want: "Tee"},
		{name: "picks bottoms when choosing a top", selected: []service.Item{tee, jeans}, slot: "Tops", want: "Jeans"},
		{name: "skips pieces without a colour", selected: []service.Item{plain, watch}, slot: "Tops", want: "Watch"},
		{name: "nothing to pair with", selected: []service.Item{tee, plain}, slot: "Tops", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.PickerAnchor(tt.selected, tt.slot)
			if tt.want == "" {
				assert.Nil(t, got)
				return
			}
			assert.Equal(t, tt.want, got.Name)
		})
	}
}

func TestUnitPickerFormalities(t *testing.T) {
	t.Parallel()

	items := []service.Item{
		{Category: "Tops", Formality: "smart"},
		{Category: "Tops", Formality: "casual"},
		{Category: "Tops", Formality: "smart"},
		{Category: "Tops"},
		{Category: "Bottoms", Formality: "formal"},
	}

	assert.Equal(t, []string{"casual", "smart"}, service.PickerFormalities(items, "Tops"))
}
