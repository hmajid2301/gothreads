package components_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitOutfitCard(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	priced := service.Outfit{
		Name:      "Bomber & Jeans",
		Seasons:   []string{"autumn", "winter"},
		WornCount: 3,
		LastWorn:  time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
		Occasions: []service.OccasionCount{
			{Occasion: service.Occasion{Name: "Work"}, Count: 1},
			{Occasion: service.Occasion{Name: "Weekend"}, Count: 2},
		},
		Items: []service.Item{
			{Name: "Bomber", Category: "Outerwear", Brand: "Alpha", ColorSwatch: "Orange", Formality: "casual", WearCount: 10, Price: gbp(9000)},
			{Name: "Tee", Category: "Tops", Brand: "Uniqlo", ColorSwatch: "White", Formality: "casual", WearCount: 20, Price: gbp(1000)},
			{Name: "Jeans", Category: "Bottoms", Brand: "Levi's", ColorSwatch: "Navy", Formality: "smart_casual", WearCount: 40},
		},
	}
	unpriced := service.Outfit{
		Name:  "Plain",
		Items: []service.Item{{Name: "Tee", Category: "Tops", ColorSwatch: "Navy"}, {Name: "Chinos", Category: "Bottoms", ColorSwatch: "Navy"}},
	}
	many := service.Outfit{Name: "Lots", Items: []service.Item{
		{Name: "Coat", Category: "Outerwear"}, {Name: "Shirt", Category: "Tops"}, {Name: "Trousers", Category: "Bottoms"},
		{Name: "Boots", Category: "Shoes"}, {Name: "Scarf", Category: "Accessories"}, {Name: "Hat", Category: "Accessories"},
	}}

	tests := []struct {
		name    string
		in      components.OutfitCardInput
		want    []string
		missing []string
	}{
		{
			name: "owner card shows type line and wear stats from real data",
			in:   components.OutfitCardInput{Outfit: priced},
			want: []string{
				">Bomber &amp; Jeans</h3>",
				"CASUAL · AUTUMN/WINTER · WEEKEND",
				">Pieces</dt>", ">3</dd>",
				">Worn</dt>", ">3×</dd>",
				">Last worn</dt>", ">24 Dec 2026</dd>",
				">Per wear</dt>", ">£9.50</dd>",
				">10×</span>",
			},
		},
		{
			name:    "no prices or wears show a dash",
			in:      components.OutfitCardInput{Outfit: unpriced},
			want:    []string{">Per wear</dt>", ">—</dd>", "NAVY TYPE"},
			missing: []string{"£"},
		},
		{
			name: "public card keeps to what the shared page shows",
			in:   components.OutfitCardInput{Outfit: priced, Public: true},
			want: []string{
				">Pieces</dt>", ">Colours</dt>", ">Brands</dt>", "Uniqlo", "ORANGE TYPE",
			},
			missing: []string{"Worn", "Last worn", "Per wear", "£", "WEEKEND", "AUTUMN", "CASUAL", "10×"},
		},
		{
			name: "long outfits list four moves and a count",
			in:   components.OutfitCardInput{Outfit: many},
			want: []string{"Coat", "Shirt", "Trousers", "Boots", "+2 more"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.OutfitCard(tt.in).Render(t.Context(), &buf))
			html := buf.String()

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
