package pages

import (
	"fmt"
	"net/url"
	"strings"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

type builderItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	ImageURL string `json:"imageUrl"`
	Layer    int    `json:"layer"`
}

func selectedBuilderItems(items []service.Item) []builderItem {
	out := make([]builderItem, len(items))
	for i, item := range items {
		out[i] = builderItem{ID: item.ID.String(), Name: item.Name, Category: item.Category, ImageURL: components.Thumb(item.ImageURL), Layer: service.FlatLayLayer(item)}
	}
	return out
}

func builderTitle(outfit *service.Outfit) string {
	if outfit == nil {
		return "Build Outfit"
	}
	return "Edit Outfit"
}

func builderBackURL(outfit *service.Outfit) string {
	if outfit == nil {
		return "/outfits"
	}
	return fmt.Sprintf("/outfits/%s", outfit.ID.String())
}

func builderBackLabel(outfit *service.Outfit) string {
	if outfit == nil {
		return "Back to outfits"
	}
	return "Back to outfit"
}

func outfitsSubtitle(count int, occasion string) string {
	if occasion == "" {
		return fmt.Sprintf("%d outfits saved", count)
	}
	return fmt.Sprintf("%d %s outfits", count, occasion)
}

func occasionFilterURL(occasion string) string {
	if occasion == "" {
		return "/outfits"
	}
	return fmt.Sprintf("/outfits?occasion=%s", url.QueryEscape(occasion))
}

func builderOccasion(outfit *service.Outfit) string {
	if outfit == nil {
		return ""
	}
	return outfit.Occasion
}

func builderName(outfit *service.Outfit) string {
	if outfit == nil {
		return ""
	}
	return outfit.Name
}

func builderDescription(outfit *service.Outfit) string {
	if outfit == nil {
		return ""
	}
	return outfit.Description
}

func builderSearchText(item service.Item) string {
	parts := []string{item.Name, item.Brand, item.Color, item.Category, item.AccessoryType, item.Size}
	for _, m := range item.Materials {
		parts = append(parts, m.Name)
	}
	return strings.ToLower(strings.Join(parts, " "))
}

func builderCategories(items []service.Item) []string {
	present := map[string]bool{}
	for _, item := range items {
		present[item.Category] = true
	}
	out := make([]string, 0, len(service.ItemCategories))
	for _, c := range service.ItemCategories {
		if present[c] {
			out = append(out, c)
		}
	}
	return out
}

type builderSlotRows struct {
	Body [][]string
	Side []string
}

var builderBodyRows = [][]string{{"Outerwear", "Tops", "Dresses"}, {"Bottoms"}, {"Shoes"}}

func builderSlots(items []service.Item) builderSlotRows {
	present := map[string]bool{}
	for _, item := range items {
		present[item.Category] = true
	}
	var rows builderSlotRows
	for _, row := range builderBodyRows {
		var kept []string
		for _, c := range row {
			if present[c] {
				kept = append(kept, c)
			}
		}
		if len(kept) > 0 {
			rows.Body = append(rows.Body, kept)
		}
	}
	if present["Accessories"] {
		rows.Side = []string{"Accessories"}
	}
	return rows
}
