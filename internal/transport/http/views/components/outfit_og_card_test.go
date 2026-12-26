package components_test

import (
	"image/color"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/service/ogcard"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitOutfitOGCard(t *testing.T) {
	t.Parallel()

	rating := 9
	items := []service.Item{
		{Name: "Navy Blazer", Category: "Outerwear", Brand: "Suitsupply", ColorSwatch: "Navy", Formality: "smart_casual", ImageURL: "/images/items/u/blazer.png"},
		{Name: "Oxford Shirt", Category: "Tops", Brand: "Uniqlo", ColorSwatch: "White", Formality: "smart_casual", ImageURL: "https://cdn.example.com/shirt.jpg"},
		{Name: "Chinos", Category: "Bottoms", ColorSwatch: "Stone", Formality: "smart_casual"},
		{Name: "Loafers", Category: "Shoes", Brand: "Loake", ColorSwatch: "Brown", Formality: "smart"},
		{Name: "Watch", Category: "Accessories", Brand: "Seiko", ColorSwatch: "Silver"},
	}

	tests := []struct {
		name   string
		outfit service.Outfit
		owner  string
		want   ogcard.Card
	}{
		{
			name: "public card with cover, pieces and stats",
			outfit: service.Outfit{
				ID: uuid.Must(uuid.FromString("0193abcd-1234-7000-8000-000000000001")), Name: "Office Friday", Items: items,
				Cover: "/images/outfits/u/cover.jpg", ManualRating: &rating, Seasons: []string{"autumn"},
			},
			owner: "Haseeb",
			want: ogcard.Card{
				Name: "Office Friday", Code: "OUT-00000001", Type: "[Effect Monster]", Owner: "by Haseeb",
				Frame: ogcard.Primary, HeroKey: "outfits/u/cover.jpg",
				Pieces: []ogcard.Piece{
					{Name: "Navy Blazer", Brand: "Suitsupply", ImageKey: "items/u/blazer.png", Fill: ogcard.Secondary},
					{Name: "Oxford Shirt", Brand: "Uniqlo", Fill: ogcard.Accent},
					{Name: "Chinos", Fill: ogcard.Info},
					{Name: "Loafers", Brand: "Loake", Fill: ogcard.Primary},
				},
				More:  1,
				Stats: []ogcard.Stat{{Label: "Pieces", Value: "5"}, {Label: "Colours", Value: "3"}, {Label: "Brands", Value: "4"}},
			},
		},
		{
			name:   "first photo, no owner and an empty outfit",
			outfit: service.Outfit{ID: uuid.Must(uuid.FromString("0193abcd-1234-7000-8000-000000000003")), Name: "Draft", Photos: []service.OutfitPhoto{{ImageURL: "/images/outfits/u/p1.jpg"}}},
			want: ogcard.Card{
				Name: "Draft", Code: "OUT-00000003", Type: "[Ritual Monster]", Frame: ogcard.Info, HeroKey: "outfits/u/p1.jpg",
				Stats: []ogcard.Stat{{Label: "Pieces", Value: "0"}, {Label: "Colours", Value: "—"}, {Label: "Brands", Value: "—"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := components.OutfitOGCard(components.OutfitOGCardInput{Outfit: tt.outfit, Owner: tt.owner})

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitOutfitCardKindFrameColour(t *testing.T) {
	t.Parallel()

	tests := []struct {
		kind components.OutfitCardKind
		want color.RGBA
	}{
		{kind: components.OutfitCardNormal, want: ogcard.Highlight},
		{kind: components.OutfitCardEffect, want: ogcard.Primary},
		{kind: components.OutfitCardSpell, want: ogcard.Secondary},
		{kind: components.OutfitCardTrap, want: ogcard.Accent},
		{kind: components.OutfitCardRitual, want: ogcard.Info},
	}

	for _, tt := range tests {
		t.Run(tt.kind.Label(), func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.kind.FrameColour())
		})
	}
}
