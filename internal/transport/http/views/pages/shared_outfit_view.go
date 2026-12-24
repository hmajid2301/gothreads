package pages

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"gothreads/internal/service"
	"gothreads/internal/service/colours"
	"gothreads/internal/transport/http/views/components"
)

type sharedLayRow struct {
	Label string
	Lines [][]int
}

type sharedOutfitPhoto struct {
	Src   string `json:"src"`
	Thumb string `json:"thumb"`
	Label string `json:"label"`
}

type sharedDialogItem struct {
	Name      string   `json:"name"`
	Brand     string   `json:"brand,omitempty"`
	Category  string   `json:"category"`
	CatClass  string   `json:"catClass"`
	Swatch    string   `json:"swatch"`
	Colour    string   `json:"colour,omitempty"`
	Size      string   `json:"size,omitempty"`
	Desc      string   `json:"desc,omitempty"`
	Materials string   `json:"materials,omitempty"`
	Shop      string   `json:"shop,omitempty"`
	ShopURL   string   `json:"shopUrl,omitempty"`
	Emoji     string   `json:"emoji"`
	Gallery   []sharedImage `json:"gallery"`
}

type sharedImage struct {
	Src   string `json:"src"`
	Thumb string `json:"thumb"`
}

var sharedUpperRanks = map[string]int{"Outerwear": 0, "Dresses": 1, "Tops": 2}

var sharedAccessoryRanks = map[string]int{
	"Hat": 0, "Sunglasses": 1, "Scarf": 2, "Tie": 3, "Jewellery": 4,
	"Watch": 5, "Gloves": 6, "Bag": 7, "Belt": 8, "Socks": 9, "Other": 10,
}

func sharedLayRows(items []service.Item) []sharedLayRow {
	var rows []sharedLayRow
	if upper := sharedRanksLine(items, sharedUpperRanks); len(upper) > 0 {
		rows = append(rows, sharedLayRow{Label: "Upper", Lines: [][]int{upper}})
	}
	var lower [][]int
	for _, category := range []string{"Bottoms", "Shoes"} {
		if line := sharedCategoryLine(items, category); len(line) > 0 {
			lower = append(lower, line)
		}
	}
	if len(lower) > 0 {
		rows = append(rows, sharedLayRow{Label: "Lower", Lines: lower})
	}
	if accessories := sharedAccessoryLine(items); len(accessories) > 0 {
		rows = append(rows, sharedLayRow{Label: "Accessories", Lines: [][]int{accessories}})
	}
	return rows
}

func sharedCategoryLine(items []service.Item, category string) []int {
	var line []int
	for i, item := range items {
		if item.Category == category {
			line = append(line, i)
		}
	}
	return line
}

func sharedRanksLine(items []service.Item, ranks map[string]int) []int {
	line := make([]int, 0, len(items))
	for i, item := range items {
		if _, ok := ranks[item.Category]; ok {
			line = append(line, i)
		}
	}
	sort.SliceStable(line, func(a, b int) bool {
		return ranks[items[line[a]].Category] < ranks[items[line[b]].Category]
	})
	return line
}

func sharedAccessoryLine(items []service.Item) []int {
	line := make([]int, 0, len(items))
	for i, item := range items {
		if item.Category == "Accessories" {
			line = append(line, i)
		}
	}
	rank := func(item service.Item) int {
		if r, ok := sharedAccessoryRanks[item.AccessoryType]; ok {
			return r
		}
		return len(sharedAccessoryRanks) + 1
	}
	sort.SliceStable(line, func(a, b int) bool {
		return rank(items[line[a]]) < rank(items[line[b]])
	})
	return line
}

func sharedOutfitPhotos(outfit service.Outfit) []sharedOutfitPhoto {
	photos := make([]sharedOutfitPhoto, 0, len(outfit.Photos))
	for i, photo := range outfit.Photos {
		label := "Photo"
		if i == 0 {
			label = "Cover"
		}
		photos = append(photos, sharedOutfitPhoto{Src: photo.ImageURL, Thumb: components.Thumb(photo.ImageURL), Label: label})
	}
	return photos
}

func sharedDialogItems(items []service.Item, showSizes bool) []sharedDialogItem {
	out := make([]sharedDialogItem, 0, len(items))
	for _, item := range items {
		swatch, colour := sharedItemColour(item)
		dialog := sharedDialogItem{
			Name:      item.Name,
			Brand:     item.Brand,
			Category:  item.Category,
			CatClass:  components.CategoryChipClasses(item.Category),
			Swatch:    components.SwatchClass(swatch),
			Colour:    colour,
			Desc:      item.Description,
			Materials: service.FormatMaterials(item.Materials),
			Emoji:     components.CategoryEmoji(item.Category),
			Gallery:   sharedItemGallery(item),
		}
		dialog.Size = sharedItemSize(item, showSizes)
		dialog.Shop, dialog.ShopURL = sharedShopLink(item.SourceURL)
		out = append(out, dialog)
	}
	return out
}

func sharedItemColour(item service.Item) (swatch, text string) {
	swatch = item.ColorSwatch
	if components.SwatchClass(swatch) == "" {
		swatch = colours.Match(item.Color)
	}
	text = strings.TrimSpace(item.Color)
	if text == "" {
		text = swatch
	}
	return swatch, text
}

func sharedItemGallery(item service.Item) []sharedImage {
	gallery := make([]sharedImage, 0, len(item.Photos)+1)
	if item.ImageURL != "" {
		gallery = append(gallery, sharedImage{Src: item.ImageURL, Thumb: components.Thumb(item.ImageURL)})
	}
	for _, photo := range item.Photos {
		gallery = append(gallery, sharedImage{Src: photo.ImageURL, Thumb: components.Thumb(photo.ImageURL)})
	}
	return gallery
}

func sharedItemSize(item service.Item, showSizes bool) string {
	if !showSizes {
		return ""
	}
	label := item.Size.Label()
	if label == "" {
		return ""
	}
	if item.Size.Fit != "" {
		label = fmt.Sprintf("%s · %s", label, item.Size.Fit.Label())
	}
	return label
}

func sharedShopLink(raw string) (host, href string) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", ""
	}
	return u.Hostname(), u.String()
}

func sharedMetaLine(itemCount, photoCount int) string {
	s := fmt.Sprintf("%d item", itemCount)
	if itemCount != 1 {
		s += "s"
	}
	if photoCount > 0 {
		s += fmt.Sprintf(" · %d photo", photoCount)
		if photoCount != 1 {
			s += "s"
		}
	}
	return s
}
