package components_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitOutfitCard(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	priced := service.Outfit{
		ID:        uuid.Must(uuid.FromString("0193abcd-1234-7000-8000-00007f3a9c21")),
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
	rated := priced
	rated.ManualRating, rated.AIRatingScore = ptr(8), ptr(7)
	rated.AIRatingFeedback = "  Earthy layers that work hard.  "
	rated.Favourite = true
	withFormality := func(f string) service.Outfit {
		return service.Outfit{Name: "Fit", Items: []service.Item{{Name: "Shirt", Category: "Tops", Formality: f}}}
	}
	const collage = "bg-surface grid aspect-4/3 place-items-center"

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
				"[Casual / Autumn·Winter / Weekend]",
				">OUT-7F3A9C21</p>",
				">Worn</dt>", ">3×</dd>",
				">Per wear</dt>", ">£9.50/wear</dd>",
				">10×</span>",
			},
			missing: []string{"Last worn"},
		},
		{
			name:    "never worn shows a dash for per wear even with prices",
			in:      components.OutfitCardInput{Outfit: neverWorn},
			want:    []string{">0×</dd>", ">—/wear</dd>"},
			missing: []string{"£", " + "},
		},
		{
			name: "both ratings fill the stars and the score row",
			in:   components.OutfitCardInput{Outfit: rated},
			want: []string{
				`aria-label="Level 8 of 10"`,
				`>You</dt><dd><span aria-hidden="true">/</span>8</dd>`,
				`>AI</dt><dd><span aria-hidden="true">/</span>7</dd>`,
			},
			missing: []string{"Not rated"},
		},
		{
			name: "missing ratings show empty stars and question marks",
			in:   components.OutfitCardInput{Outfit: priced},
			want: []string{
				`aria-label="Not rated"`,
				`>You</dt><dd><span aria-hidden="true">/</span>?</dd>`,
				`>AI</dt><dd><span aria-hidden="true">/</span>?</dd>`,
			},
			missing: []string{">★</span>"},
		},
		{
			name: "stored AI feedback is the flavour text",
			in:   components.OutfitCardInput{Outfit: rated},
			want: []string{`italic">Earthy layers that work hard.</p>`},
		},
		{
			name:    "no AI feedback leaves the flavour text out",
			in:      components.OutfitCardInput{Outfit: priced},
			missing: []string{"italic"},
		},
		{
			name: "favourites get the holo foil",
			in:   components.OutfitCardInput{Outfit: rated},
			want: []string{"animate-foil", "pointer-events-none", "motion-reduce:hidden"},
		},
		{
			name:    "non-favourites stay solid",
			in:      components.OutfitCardInput{Outfit: priced},
			missing: []string{"animate-foil"},
		},
		{
			name: "cover photo replaces the collage",
			in:   components.OutfitCardInput{Outfit: covered},
			want: []string{`<img src="/images/outfit-photos/cover.png?w=480" alt="Covered photo" class="aspect-4/3 w-full rounded-md object-cover`},
			missing: []string{"older.png", collage},
		},
		{
			name:    "first you in this photo stands in for a missing cover",
			in:      components.OutfitCardInput{Outfit: photoOnly},
			want:    []string{`src="/images/outfit-photos/me.png?w=480" alt="Snapped photo"`},
			missing: []string{collage},
		},
		{
			name:    "no photo keeps the item collage",
			in:      components.OutfitCardInput{Outfit: unpriced},
			want:    []string{collage},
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
			name:    "an occasion named like the formality is not repeated",
			in:      components.OutfitCardInput{Outfit: service.Outfit{Name: "Cosy", Items: priced.Items[:2], Occasions: []service.OccasionCount{{Occasion: service.Occasion{Name: "Casual"}, Count: 2}}}},
			want:    []string{"[Casual]"},
			missing: []string{"Casual / Casual"},
		},
		{
			name:    "no formality falls back to the colour type on a neutral frame",
			in:      components.OutfitCardInput{Outfit: unpriced},
			want:    []string{"[Navy type]", "bg-surface text-foreground"},
			missing: []string{"£", "attribute", ">OUT-"},
		},
		{
			name: "public card keeps to what the shared page shows",
			in:   components.OutfitCardInput{Outfit: rated, Public: true},
			want: []string{
				">Pieces</dt>", ">Colours</dt>", ">Brands</dt>", "Uniqlo", "[Orange type]", "bg-surface text-foreground",
			},
			missing: []string{
				"Worn", "Per wear", "£", "Weekend", "Autumn", "Casual", "10×",
				">You</dt>", ">AI</dt>", "Level 8", "Earthy layers", "animate-foil", "attribute",
			},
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

			html := renderOutfitCard(t, tt.in)

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}

	t.Run("frame and attribute follow formality", func(t *testing.T) {
		t.Parallel()

		frames := []struct {
			formality string
			frame     string
			attribute string
		}{
			{formality: "casual", frame: "bg-highlight text-ink", attribute: `aria-label="Casual attribute"`},
			{formality: "smart_casual", frame: "bg-primary text-ink", attribute: `aria-label="Smart casual attribute"`},
			{formality: "smart", frame: "bg-secondary text-ink", attribute: `aria-label="Smart attribute"`},
			{formality: "formal", frame: "bg-info text-ink", attribute: `aria-label="Formal attribute"`},
		}
		for _, f := range frames {
			html := renderOutfitCard(t, components.OutfitCardInput{Outfit: withFormality(f.formality)})

			assert.Contains(t, html, f.frame, f.formality)
			assert.Contains(t, html, f.attribute, f.formality)
		}
	})

	t.Run("foil paints under the card text", func(t *testing.T) {
		t.Parallel()

		html := renderOutfitCard(t, components.OutfitCardInput{Outfit: rated})

		foil := strings.Index(html, "mix-blend-overlay")
		require.NotEqual(t, -1, foil)
		assert.Less(t, foil, strings.Index(html, "<h3"))
		assert.Equal(t, 5, strings.Count(html, `class="bg-card text-foreground border-border relative`)+strings.Count(html, `class="relative mt-`)+strings.Count(html, `class="border-border bg-card relative`))
	})

	t.Run("stars fill to the rating", func(t *testing.T) {
		t.Parallel()

		levels := []struct {
			rating *int
			filled int
		}{
			{rating: nil, filled: 0},
			{rating: ptr(0), filled: 0},
			{rating: ptr(4), filled: 4},
			{rating: ptr(10), filled: 10},
		}
		for _, l := range levels {
			o := priced
			o.ManualRating = l.rating

			html := renderOutfitCard(t, components.OutfitCardInput{Outfit: o})

			assert.Equal(t, l.filled, strings.Count(html, ">★</span>"))
			assert.Equal(t, 10, strings.Count(html, "h-5 w-5"))
		}
	})
}

func renderOutfitCard(t *testing.T, in components.OutfitCardInput) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, components.OutfitCard(in).Render(t.Context(), &buf))
	return buf.String()
}

func ptr(n int) *int { return &n }
