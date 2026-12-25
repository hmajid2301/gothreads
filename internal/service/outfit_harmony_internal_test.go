package service

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/outfitformula"
)

func TestUnitRulesHarmony(t *testing.T) {
	t.Parallel()

	navy := harmonyItem("Navy Blazer", "Navy", "")
	white := harmonyItem("White Tee", "", "white")
	red := harmonyItem("Red Tee", "Red", "")
	pink := harmonyItem("Pink Trousers", "Pink", "")
	green := harmonyItem("Green Jumper", "Green", "")
	blue := harmonyItem("Blue Jeans", "Blue", "")
	pattern := harmonyItem("Floral Shirt", "Pattern", "")
	stripes := harmonyItem("Breton Top", "", "stripes")
	plain := harmonyItem("Mystery Scarf", "", "")

	tests := []struct {
		name       string
		items      []Item
		overrides  []outfitformula.Override
		wantNil    bool
		wantScore  int
		wantReason string
		wantSwatch []string
	}{
		{name: "one swatched item has no harmony", items: []Item{navy, plain}, wantNil: true},
		{name: "no items has no harmony", wantNil: true},
		{
			name: "neutrals score 10", items: []Item{navy, white, plain},
			wantScore: 10, wantReason: "Every colour pair works together.", wantSwatch: []string{"Navy", "White"},
		},
		{
			name: "a clash costs 3", items: []Item{red, pink},
			wantScore: 7, wantReason: "Red and pink tend to clash (Red Tee, Pink Trousers).", wantSwatch: []string{"Red", "Pink"},
		},
		{
			name: "an OK pair costs 1", items: []Item{green, blue, white},
			wantScore: 9, wantReason: "Green with blue is an OK pairing rather than a strong one (Green Jumper, Blue Jeans).", wantSwatch: []string{"Green", "Blue", "White"},
		},
		{
			name: "two patterns clash", items: []Item{pattern, stripes},
			wantScore: 7, wantReason: "Pattern and stripes tend to clash (Floral Shirt, Breton Top).", wantSwatch: []string{"Pattern", "Stripes"},
		},
		{
			name: "clashes floor at zero", items: []Item{red, pink, harmonyItem("Pink Scarf", "Pink", ""), harmonyItem("Red Socks", "Red", ""), harmonyItem("Orange Hat", "Orange", "")},
			wantScore: 0, wantReason: "Red and pink tend to clash (Red Tee, Pink Trousers).", wantSwatch: []string{"Red", "Pink", "Pink", "Red", "Orange"},
		},
		{
			name: "user override turns a clash fine", items: []Item{red, pink},
			overrides: []outfitformula.Override{{A: "Pink", B: "Red", Verdict: outfitformula.VerdictFine}},
			wantScore: 10, wantReason: "Every colour pair works together.", wantSwatch: []string{"Red", "Pink"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := rulesHarmony(tt.items, outfitformula.EffectiveHarmonies(tt.overrides))

			if tt.wantNil {
				assert.Nil(t, got)
				return
			}
			assert.Equal(t, tt.wantScore, got.Score)
			assert.Equal(t, HarmonySourceRules, got.Source)
			assert.Empty(t, got.Scheme)
			assert.Empty(t, got.Swaps)
			assert.Equal(t, tt.wantReason, got.Reason)
			var swatches []string
			for _, c := range got.Palette {
				swatches = append(swatches, c.Swatch)
			}
			assert.Equal(t, tt.wantSwatch, swatches)
		})
	}
}

func TestUnitPhotoHarmony(t *testing.T) {
	t.Parallel()

	blazer := harmonyItem("Navy Blazer", "Navy", "")
	tee := harmonyItem("Rust Tee", "", "rust")
	chinos := harmonyItem("Grey Chinos", "Grey", "")
	items := []Item{blazer, tee, chinos}

	tests := []struct {
		name  string
		reply *ai.RatingHarmony
		want  *OutfitHarmony
	}{
		{name: "no harmony", reply: nil, want: nil},
		{
			name: "refs map to items and unknown refs drop",
			reply: &ai.RatingHarmony{
				Score: 8, Scheme: "complementary", Reason: "Rust lifts the navy.",
				Palette: []ai.HarmonyColour{{Ref: 1, Colour: "navy"}, {Ref: 2, Colour: "burnt orange"}, {Ref: 9, Colour: "red"}, {Ref: 0, Colour: "red"}, {Ref: 1, Colour: "blue"}, {Ref: 3, Colour: " "}, {Ref: 3, Colour: "taupe-ish"}},
				Swaps:   []ai.HarmonySwap{{Ref: 7, Hint: "nope"}, {Ref: 3, Hint: "Try white chinos"}, {Ref: 2, Hint: " "}, {Ref: 1, Hint: "A camel coat"}, {Ref: 2, Hint: "Third swap"}},
			},
			want: &OutfitHarmony{
				Score: 8, Source: HarmonySourcePhotos, Scheme: "complementary", Reason: "Rust lifts the navy.",
				Palette: []HarmonyColour{
					{ItemID: blazer.ID, Name: "Navy Blazer", Colour: "navy", Swatch: "Navy"},
					{ItemID: tee.ID, Name: "Rust Tee", Colour: "burnt orange", Swatch: "Orange"},
					{ItemID: chinos.ID, Name: "Grey Chinos", Colour: "taupe-ish", Swatch: "Beige"},
				},
				Swaps: []HarmonySwap{
					{ItemID: chinos.ID, Name: "Grey Chinos", Hint: "Try white chinos"},
					{ItemID: blazer.ID, Name: "Navy Blazer", Hint: "A camel coat"},
				},
			},
		},
		{
			name:  "unmatched colour words fall back to the item swatch",
			reply: &ai.RatingHarmony{Score: 3, Scheme: "none", Palette: []ai.HarmonyColour{{Ref: 3, Colour: "heather"}}},
			want: &OutfitHarmony{
				Score: 3, Source: HarmonySourcePhotos, Scheme: "none",
				Palette: []HarmonyColour{{ItemID: chinos.ID, Name: "Grey Chinos", Colour: "heather", Swatch: "Grey"}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := photoHarmony(tt.reply, items)

			assert.Equal(t, tt.want, got)
		})
	}
}

func harmonyItem(name, swatch, colour string) Item {
	return Item{ID: uuid.Must(uuid.NewV7()), Name: name, ColorSwatch: swatch, Color: colour}
}
