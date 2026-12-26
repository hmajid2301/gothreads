package components_test

import (
	"bytes"
	"fmt"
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
				"[Casual / Normal Monster / Autumn·Winter / Weekend]",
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
			want:    []string{`italic">Earthy layers that work hard.</p>`},
			missing: []string{"Oxford cloth"},
		},
		{
			name: "no AI feedback falls back to a clothing fact",
			in:   components.OutfitCardInput{Outfit: priced},
			want: []string{`italic">Oxford cloth is a basketweave cotton, the classic fabric of the button-down shirt.</p>`},
		},
		{
			name: "blank AI feedback falls back to a clothing fact",
			in:   components.OutfitCardInput{Outfit: withFeedback(priced, "   ")},
			want: []string{`italic">Oxford cloth is a basketweave cotton`},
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
			want:    []string{"[Casual / Normal Monster]"},
			missing: []string{"Casual / Casual"},
		},
		{
			name:    "no formality leaves just the card type",
			in:      components.OutfitCardInput{Outfit: unpriced},
			want:    []string{"[Normal Monster]", "bg-highlight text-ink"},
			missing: []string{"£", "attribute", ">OUT-"},
		},
		{
			name: "public card keeps to what the shared page shows",
			in:   components.OutfitCardInput{Outfit: rated, Public: true},
			want: []string{
				">Pieces</dt>", ">Colours</dt>", ">Brands</dt>", "Uniqlo", "[Normal Monster]", "bg-highlight text-ink",
				`italic">Oxford cloth is a basketweave cotton`,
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

	t.Run("attribute and type line follow formality", func(t *testing.T) {
		t.Parallel()

		attributes := []struct {
			formality string
			attribute string
			typeLine  string
		}{
			{formality: "casual", attribute: `bg-highlight border-border text-ink`, typeLine: "[Casual / Normal Monster]"},
			{formality: "smart_casual", attribute: `bg-primary border-border text-ink`, typeLine: "[Smart casual / Normal Monster]"},
			{formality: "smart", attribute: `bg-secondary border-border text-ink`, typeLine: "[Smart / Normal Monster]"},
			{formality: "formal", attribute: `bg-info border-border text-ink`, typeLine: "[Formal / Normal Monster]"},
		}
		for _, a := range attributes {
			html := renderOutfitCard(t, components.OutfitCardInput{Outfit: withFormality(a.formality)})

			assert.Contains(t, html, a.attribute, a.formality)
			assert.Contains(t, html, a.typeLine, a.formality)
			assert.Contains(t, html, `border-3 p-3 bg-highlight text-ink">`, a.formality)
		}
	})

	t.Run("frame and type follow the outfit ID on both cards", func(t *testing.T) {
		t.Parallel()

		frames := []struct {
			id    string
			frame string
			kind  string
		}{
			{id: "0193abcd-1234-7000-8000-000000000007", frame: "bg-highlight text-ink", kind: "Normal Monster"},
			{id: "0193abcd-1234-7000-8000-000000000001", frame: "bg-primary text-ink", kind: "Effect Monster"},
			{id: "0193abcd-1234-7000-8000-000000000005", frame: "bg-secondary text-ink", kind: "Spell Card"},
			{id: "0193abcd-1234-7000-8000-000000000002", frame: "bg-accent text-ink", kind: "Trap Card"},
			{id: "0193abcd-1234-7000-8000-000000000003", frame: "bg-info text-ink", kind: "Ritual Monster"},
		}
		for _, f := range frames {
			o := withFormality("smart")
			o.ID = uuid.Must(uuid.FromString(f.id))

			for _, public := range []bool{false, true} {
				html := renderOutfitCard(t, components.OutfitCardInput{Outfit: o, Public: public})

				assert.Contains(t, html, fmt.Sprintf(`border-3 p-3 %s">`, f.frame), f.kind)
				assert.Contains(t, html, f.kind, f.kind)
			}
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

func TestUnitOutfitCardFoil(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{ID: uuid.Must(uuid.FromString("0193abcd-1234-7000-8000-00007f3a9c21")), Name: "Rust & denim"}
	favourite := outfit
	favourite.Favourite = true

	tests := []struct {
		name string
		in   components.OutfitCardInput
		want bool
	}{
		{name: "favourite is foil", in: components.OutfitCardInput{Outfit: favourite}, want: true},
		{name: "plain is not foil", in: components.OutfitCardInput{Outfit: outfit}},
		{name: "public favourite is not foil", in: components.OutfitCardInput{Outfit: favourite, Public: true}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := renderOutfitCard(t, tt.in)

			assert.Equal(t, tt.want, strings.Contains(html, "animate-foil"))
		})
	}
}

func TestUnitOutfitCardKindFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		id   string
		want components.OutfitCardKind
	}{
		{id: "0193abcd-1234-7000-8000-000000000007", want: components.OutfitCardNormal},
		{id: "0193abcd-1234-7000-8000-000000000001", want: components.OutfitCardEffect},
		{id: "0193abcd-1234-7000-8000-000000000005", want: components.OutfitCardSpell},
		{id: "0193abcd-1234-7000-8000-000000000002", want: components.OutfitCardTrap},
		{id: "0193abcd-1234-7000-8000-000000000003", want: components.OutfitCardRitual},
		{id: "00000000-0000-0000-0000-000000000000", want: components.OutfitCardNormal},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			t.Parallel()

			id := uuid.Must(uuid.FromString(tt.id))

			assert.Equal(t, tt.want, components.OutfitCardKindFor(id))
			assert.Equal(t, components.OutfitCardKindFor(id), components.OutfitCardKindFor(uuid.Must(uuid.FromString(tt.id))))
		})
	}

	t.Run("every type is reachable", func(t *testing.T) {
		t.Parallel()

		seen := map[components.OutfitCardKind]bool{}
		for i := range 100 {
			var id uuid.UUID
			id[15] = byte(i)
			seen[components.OutfitCardKindFor(id)] = true
		}

		assert.Len(t, seen, 5)
	})
}

func renderOutfitCard(t *testing.T, in components.OutfitCardInput) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, components.OutfitCard(in).Render(t.Context(), &buf))
	return buf.String()
}

func ptr(n int) *int { return &n }


func withFeedback(o service.Outfit, feedback string) service.Outfit {
	o.AIRatingFeedback = feedback
	return o
}
