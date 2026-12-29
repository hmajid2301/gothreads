package service

import (
	"slices"

	"github.com/gofrs/uuid/v5"
)

type CoreSlot int

const (
	CoreOuter CoreSlot = iota
	CoreTop
	CoreBottom
	CoreShoes
)

var CoreSlotNames = [4]string{"outer layer", "top", "bottom", "shoes"}

// Outdoor layers (the outdoor_layer flag, or a coat, jacket, raincoat) sit over a blazer, which sits over knitwear.
func outerRank(item Item) int {
	switch {
	case IsOutdoorLayer(item):
		return 0
	case item.OuterwearType == "Blazer":
		return 1
	default:
		return 2
	}
}

func CorePieces(items []Item) [4]*Item {
	var core [4]*Item
	var outers []*Item
	for i := range items {
		item := &items[i]
		switch {
		case IsSuit(*item) || item.Category == "Bottoms":
			if core[CoreBottom] == nil {
				core[CoreBottom] = item
			}
		case item.Category == "Tops" || item.Category == "Dresses":
			if core[CoreTop] == nil {
				core[CoreTop] = item
			}
		case item.Category == "Shoes":
			if core[CoreShoes] == nil {
				core[CoreShoes] = item
			}
		case item.Category == "Outerwear":
			outers = append(outers, item)
		}
	}
	slices.SortStableFunc(outers, func(a, b *Item) int { return outerRank(*a) - outerRank(*b) })
	if core[CoreTop] == nil && len(outers) > 0 && outerRank(*outers[len(outers)-1]) > 0 {
		core[CoreTop] = outers[len(outers)-1]
		outers = outers[:len(outers)-1]
	}
	if len(outers) > 0 {
		core[CoreOuter] = outers[0]
	}
	return core
}

func CoreSlotOf(items []Item, id uuid.UUID) (CoreSlot, bool) {
	for slot, item := range CorePieces(items) {
		if item != nil && item.ID == id {
			return CoreSlot(slot), true
		}
	}
	return 0, false
}

func ExtraPieces(items []Item) []Item {
	core := CorePieces(items)
	var extras []Item
	for i := range items {
		if !slices.Contains(core[:], &items[i]) {
			extras = append(extras, items[i])
		}
	}
	return extras
}
