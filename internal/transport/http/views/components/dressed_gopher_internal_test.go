package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitGopherSlot(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name      string
		item      service.Item
		wantSlot  gopherSlot
		wantShape string
	}{
		{name: "tee", item: service.Item{Name: "White Crew Tee", Category: "Tops"}, wantSlot: gopherTop, wantShape: "tee"},
		{name: "hoodie in tops", item: service.Item{Name: "Grey Pullover Hoodie", Category: "Tops"}, wantSlot: gopherMid, wantShape: "hoodie"},
		{name: "chinos", item: service.Item{Name: "Stone Chinos", Category: "Bottoms"}, wantSlot: gopherBottom, wantShape: "trousers"},
		{name: "joggers", item: service.Item{Name: "Navy Joggers", Category: "Bottoms"}, wantSlot: gopherBottom, wantShape: "joggers"},
		{name: "track pants", item: service.Item{Name: "Black Track Pants", Category: "Bottoms"}, wantSlot: gopherBottom, wantShape: "joggers"},
		{name: "trainers", item: service.Item{Name: "White Leather Trainers", Category: "Shoes"}, wantSlot: gopherShoes, wantShape: "trainers"},
		{name: "derbies", item: service.Item{Name: "Brown Suede Derby", Category: "Shoes"}, wantSlot: gopherShoes, wantShape: "derbies"},
		{name: "chelsea boots", item: service.Item{Name: "Chelsea Boots", Category: "Shoes"}, wantSlot: gopherShoes, wantShape: "derbies"},
		{name: "outerwear type jumper", item: service.Item{Name: "Lambswool Crew", Category: "Outerwear", OuterwearType: "Jumper"}, wantSlot: gopherMid, wantShape: "knit"},
		{name: "outerwear type hoodie", item: service.Item{Name: "Loopback Zip", Category: "Outerwear", OuterwearType: "Hoodie"}, wantSlot: gopherMid, wantShape: "hoodie"},
		{name: "outerwear type cardigan", item: service.Item{Name: "Shawl Collar", Category: "Outerwear", OuterwearType: "Cardigan"}, wantSlot: gopherMid, wantShape: "cardigan"},
		{name: "outerwear type coat", item: service.Item{Name: "Camel Overcoat", Category: "Outerwear", OuterwearType: "Coat"}, wantSlot: gopherOuter, wantShape: "coat"},
		{name: "outerwear type blazer", item: service.Item{Name: "Navy Hopsack", Category: "Outerwear", OuterwearType: "Blazer"}, wantSlot: gopherOuter, wantShape: "coat"},
		{name: "outerwear type jacket", item: service.Item{Name: "Denim Trucker", Category: "Outerwear", OuterwearType: "Jacket"}, wantSlot: gopherOuter, wantShape: "jacket"},
		{name: "jacket type named bomber", item: service.Item{Name: "Olive MA-1 Bomber", Category: "Outerwear", OuterwearType: "Jacket"}, wantSlot: gopherOuter, wantShape: "bomber"},
		{name: "type beats name", item: service.Item{Name: "Hooded Parka Coat", Category: "Outerwear", OuterwearType: "Fleece"}, wantSlot: gopherMid, wantShape: "knit"},
		{name: "untyped knit by name", item: service.Item{Name: "Fair Isle Sweater", Category: "Outerwear"}, wantSlot: gopherMid, wantShape: "knit"},
		{name: "untyped coat by name", item: service.Item{Name: "Trench Coat", Category: "Outerwear"}, wantSlot: gopherOuter, wantShape: "coat"},
		{name: "untyped model code after garment word", item: service.Item{Name: "Field Jacket M-65", Category: "Outerwear"}, wantSlot: gopherOuter, wantShape: "jacket"},
		{name: "untyped coat with model code", item: service.Item{Name: "Chore Coat 1A", Category: "Outerwear"}, wantSlot: gopherOuter, wantShape: "coat"},
		{name: "untyped cardigan with model code", item: service.Item{Name: "Cardigan CG-02 Navy", Category: "Outerwear"}, wantSlot: gopherMid, wantShape: "cardigan"},
		{name: "untyped unknown falls back to jacket", item: service.Item{Name: "Harrington", Category: "Outerwear"}, wantSlot: gopherOuter, wantShape: "jacket"},
		{name: "accessory type hat", item: service.Item{Name: "Ribbed Merino", Category: "Accessories", AccessoryType: "Hat"}, wantSlot: gopherHat, wantShape: "beanie"},
		{name: "accessory type scarf", item: service.Item{Name: "Lambswool Check", Category: "Accessories", AccessoryType: "Scarf"}, wantSlot: gopherScarf, wantShape: "scarf"},
		{name: "accessory type watch", item: service.Item{Name: "Seiko 5 SNK809", Category: "Accessories", AccessoryType: "Watch"}, wantSlot: gopherWatch, wantShape: "watch"},
		{name: "untyped cap by name", item: service.Item{Name: "Navy Baseball Cap", Category: "Accessories"}, wantSlot: gopherHat, wantShape: "beanie"},
		{name: "unknown accessory skipped", item: service.Item{Name: "Leather Belt", Category: "Accessories", AccessoryType: "Belt"}, wantSlot: gopherSlotCount},
		{name: "unknown category skipped", item: service.Item{Name: "Boxer Briefs", Category: "Underwear"}, wantSlot: gopherSlotCount},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			slot, shape := gopherShape(tt.item)

			assert.Equal(t, tt.wantSlot, slot)
			assert.Equal(t, tt.wantShape, shape)
		})
	}
}

func TestUnitGopherNewestItemWins(t *testing.T) {
	t.Parallel()

	tee := service.Item{Name: "White Crew Tee", Category: "Tops"}
	breton := service.Item{Name: "Navy Breton Tee", Category: "Tops"}
	belt := service.Item{Name: "Leather Belt", Category: "Accessories"}
	hoodie := service.Item{Name: "Grey Pullover Hoodie", Category: "Tops"}
	jumper := service.Item{Name: "Lambswool Jumper", Category: "Outerwear"}
	for _, tt := range []struct {
		name  string
		items []service.Item
		label string
	}{
		{name: "later top replaces earlier top", items: []service.Item{tee, breton, belt}, label: "Gopher wearing Navy Breton Tee"},
		{name: "outerwear jumper picked after hoodie", items: []service.Item{hoodie, jumper}, label: "Gopher wearing Lambswool Jumper"},
		{name: "hoodie picked after outerwear jumper", items: []service.Item{jumper, hoodie}, label: "Gopher wearing Grey Pullover Hoodie"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			worn := dressGopher(tt.items)

			assert.Equal(t, tt.label, worn.label(DressedGopherDressed))
		})
	}
}

func TestUnitGopherColour(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		item        service.Item
		wantColour  string
		wantPattern string
	}{
		{name: "swatch token", item: service.Item{Name: "Crew Tee", Category: "Tops", ColorSwatch: "Burgundy"}, wantColour: "text-swatch-burgundy"},
		{name: "swatch beats name", item: service.Item{Name: "Red Crew Tee", Category: "Tops", ColorSwatch: "Green"}, wantColour: "text-swatch-green"},
		{name: "colour field", item: service.Item{Name: "Crew Tee", Category: "Tops", Color: "Navy"}, wantColour: "text-swatch-navy"},
		{name: "name colour", item: service.Item{Name: "Olive Field Jacket", Category: "Outerwear"}, wantColour: "text-swatch-green"},
		{name: "swatch beats garment guess", item: service.Item{Name: "Relaxed Jeans", Category: "Bottoms", ColorSwatch: "Black", Color: "Red"}, wantColour: "text-swatch-black"},
		{name: "colour field beats garment guess", item: service.Item{Name: "Chinos", Category: "Bottoms", Color: "Navy"}, wantColour: "text-swatch-navy"},
		{name: "name colour beats garment guess", item: service.Item{Name: "Olive Chinos", Category: "Bottoms"}, wantColour: "text-swatch-green"},
		{name: "jeans", item: service.Item{Name: "Relaxed JEANS", Category: "Bottoms"}, wantColour: "text-swatch-blue"},
		{name: "denim", item: service.Item{Name: "Denim Jacket", Category: "Outerwear"}, wantColour: "text-swatch-blue"},
		{name: "chinos", item: service.Item{Name: "Ultimate Non-Iron Chinos", Category: "Bottoms"}, wantColour: "text-swatch-beige"},
		{name: "khakis", item: service.Item{Name: "Relaxed Khakis", Category: "Bottoms"}, wantColour: "text-swatch-beige"},
		{name: "cords", item: service.Item{Name: "Stretch Cords", Category: "Bottoms"}, wantColour: "text-swatch-brown"},
		{name: "corduroy", item: service.Item{Name: "Corduroy Overshirt", Category: "Tops"}, wantColour: "text-swatch-brown"},
		{name: "joggers", item: service.Item{Name: "Relaxed Joggers", Category: "Bottoms"}, wantColour: "text-swatch-grey"},
		{name: "sweatpants", item: service.Item{Name: "Fleece Sweatpants", Category: "Bottoms"}, wantColour: "text-swatch-grey"},
		{name: "unknown tee", item: service.Item{Name: "The Founders Tee", Category: "Tops"}, wantColour: "text-gopher-unknown"},
		{name: "unknown shoes", item: service.Item{Name: "Men's Cloud 6", Category: "Shoes"}, wantColour: "text-gopher-unknown"},
		{name: "unknown scarf with partial word", item: service.Item{Name: "Accordion Scarf", Category: "Accessories"}, wantColour: "text-gopher-unknown"},
		{name: "unknown trousers", item: service.Item{Name: "Pleated Trousers", Category: "Bottoms"}, wantColour: "text-gopher-unknown"},
		{name: "stripes swatch", item: service.Item{Name: "Breton Tee", Category: "Tops", ColorSwatch: "Stripes"}, wantColour: "text-swatch-stripes", wantPattern: "stripes"},
		{name: "striped name", item: service.Item{Name: "Navy Striped Tee", Category: "Tops"}, wantColour: "text-swatch-stripes", wantPattern: "stripes"},
		{name: "item pattern kept", item: service.Item{Name: "Flannel Shirt", Category: "Tops", ColorSwatch: "Red", Pattern: "check"}, wantColour: "text-swatch-red", wantPattern: "check"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			slot, _ := gopherShape(tt.item)
			piece := dressGopher([]service.Item{tt.item})[slot]

			assert.Equal(t, tt.wantColour, piece.colour)
			assert.Equal(t, tt.wantPattern, piece.pattern)
		})
	}
}
