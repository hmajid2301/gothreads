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
	neverWorn := service.Outfit{Name: "Fresh", Items: priced.Items}
	photoItems := []service.Item{
		{Name: "Overshirt", Category: "Outerwear", ColorSwatch: "Green", ImageURL: "/images/overshirt.png"},
		{Name: "Loafers", Category: "Shoes"},
	}
	covered := service.Outfit{Name: "Covered", Cover: "/images/outfit-photos/cover.png", Photos: []service.OutfitPhoto{{ImageURL: "/images/outfit-photos/older.png"}}, Items: photoItems}
	photoOnly := service.Outfit{Name: "Snapped", Photos: []service.OutfitPhoto{{ImageURL: "/images/outfit-photos/me.png"}}, Items: photoItems}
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
			missing: []string{"bg-gradient-to-br", "from-accent", "via-white"},
		},
		{
			name:    "never worn shows a dash for per wear even with prices",
			in:      components.OutfitCardInput{Outfit: neverWorn},
			want:    []string{">Per wear</dt>", ">—</dd>"},
			missing: []string{"£", " + "},
		},
		{
			name: "cover photo replaces the collage",
			in:   components.OutfitCardInput{Outfit: covered},
			want: []string{`<img src="/images/outfit-photos/cover.png?w=480" alt="Covered photo" class="border-border mt-3 aspect-4/3 w-full rounded-xl border-3 object-cover`},
			missing: []string{"older.png", "bg-surface mt-3 rounded-xl border-3 px-6 py-3"},
		},
		{
			name:    "first you in this photo stands in for a missing cover",
			in:      components.OutfitCardInput{Outfit: photoOnly},
			want:    []string{`src="/images/outfit-photos/me.png?w=480" alt="Snapped photo"`},
			missing: []string{"bg-surface mt-3 rounded-xl border-3 px-6 py-3"},
		},
		{
			name:    "no photo keeps the item collage",
			in:      components.OutfitCardInput{Outfit: unpriced},
			want:    []string{"bg-surface mt-3 rounded-xl border-3 px-6 py-3"},
			missing: []string{`alt="Plain photo"`},
		},
		{
			name: "items show their photo and fall back to the category emoji",
			in:   components.OutfitCardInput{Outfit: photoOnly},
			want: []string{
				"p-0.5 bg-swatch-soft-green", `<img src="/images/overshirt.png?w=480" alt="" loading="lazy"`, "object-contain",
				">👟</span>",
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
