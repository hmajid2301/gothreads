package service

import (
	"slices"
	"strings"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/formality"
	"gothreads/internal/service/outfitformula"
)

var BuilderSlots = []string{ai.OutdoorCategory, "Outerwear", "Tops", "Bottoms", "Shoes", "Accessories", ai.OutdoorAccessoriesCategory}

func BuilderSlot(item Item) string {
	switch row := OutfitItemRow(item); row {
	case "Dresses":
		return "Tops"
	case ai.OutdoorCategory, ai.OutdoorAccessoriesCategory, "Outerwear", "Tops", "Bottoms", "Shoes":
		return row
	default:
		return "Accessories"
	}
}

func InBuilderPicker(item Item, slot string) bool {
	switch slot {
	case ai.OutdoorCategory, ai.OutdoorAccessoriesCategory:
		return OutfitItemRow(item) == slot
	case "Outerwear":
		return item.Category == "Outerwear"
	case "Accessories":
		return item.Category == "Accessories" || !slices.Contains(ItemCategories, item.Category)
	case "Tops":
		return item.Category == "Tops" || item.Category == "Dresses"
	case "Bottoms", "Shoes":
		return item.Category == slot
	default:
		return false
	}
}

type PickerFilter struct {
	Slot      string
	Query     string
	Formality string
	GoesWith  *Item
	Harmonies outfitformula.Harmonies
}

func FilterPickerItems(items []Item, f PickerFilter) []Item {
	words := strings.Fields(strings.ToLower(f.Query))
	anchor := ""
	if f.GoesWith != nil {
		anchor = itemSwatch(*f.GoesWith)
	}
	var out []Item
	for _, item := range items {
		if !InBuilderPicker(item, f.Slot) {
			continue
		}
		if f.Formality != "" && item.Formality != f.Formality {
			continue
		}
		if anchor != "" && f.Harmonies != nil && f.Harmonies.Level(itemSwatch(item), anchor) != outfitformula.LevelGood {
			continue
		}
		if len(words) > 0 && !matchesAllWords(ItemSearchText(item), words) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func matchesAllWords(text string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

func ItemSearchText(item Item) string {
	parts := []string{item.Name, item.Brand, item.Color, item.Category, item.AccessoryType, item.OuterwearType, item.Size.Label()}
	for _, m := range item.Materials {
		parts = append(parts, m.Name)
	}
	return strings.ToLower(strings.Join(parts, " "))
}

var pickerAnchorOrder = []string{"Tops", "Bottoms", "Outerwear", "Shoes", "Accessories", ai.OutdoorCategory, ai.OutdoorAccessoriesCategory}

func PickerAnchor(selected []Item, slot string) *Item {
	for _, s := range pickerAnchorOrder {
		if s == slot {
			continue
		}
		for i, item := range selected {
			if BuilderSlot(item) == s && itemSwatch(item) != "" {
				return &selected[i]
			}
		}
	}
	return nil
}

func PickerFormalities(items []Item, slot string) []string {
	present := map[string]bool{}
	for _, item := range items {
		if InBuilderPicker(item, slot) {
			present[item.Formality] = true
		}
	}
	var out []string
	for _, f := range formality.Values {
		if present[f] {
			out = append(out, f)
		}
	}
	return out
}
