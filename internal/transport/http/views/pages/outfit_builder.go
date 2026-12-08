package pages

import (
	"fmt"

	"gothreads/internal/service"
)

// builderItem mirrors the Alpine selectedItems entries in the outfit builder.
type builderItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	ImageURL string `json:"imageUrl"`
}

func selectedBuilderItems(items []service.Item) []builderItem {
	out := make([]builderItem, len(items))
	for i, item := range items {
		out[i] = builderItem{ID: item.ID.String(), Name: item.Name, Category: item.Category, ImageURL: item.ImageURL}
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
