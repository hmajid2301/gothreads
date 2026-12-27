package pages

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"gothreads/internal/service"
	"gothreads/internal/service/ogcard"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/layouts"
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
	Name      string        `json:"name"`
	Brand     string        `json:"brand,omitempty"`
	Category  string        `json:"category"`
	CatClass  string        `json:"catClass"`
	Swatch    string        `json:"swatch"`
	Colour    string        `json:"colour,omitempty"`
	Size      string        `json:"size,omitempty"`
	Desc      string        `json:"desc,omitempty"`
	Materials string        `json:"materials,omitempty"`
	Shop      string        `json:"shop,omitempty"`
	ShopURL   string        `json:"shopUrl,omitempty"`
	Emoji     string        `json:"emoji"`
	Gallery   []sharedImage `json:"gallery"`
}

type sharedImage struct {
	Src   string               `json:"src"`
	Thumb string               `json:"thumb"`
	Tone  components.PhotoTone `json:"tone,omitempty"`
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
	swatch = components.ItemSwatch(item)
	text = strings.TrimSpace(item.Color)
	if text == "" {
		text = swatch
	}
	return swatch, text
}

func sharedItemGallery(item service.Item) []sharedImage {
	gallery := make([]sharedImage, 0, len(item.Photos)+1)
	if item.ImageURL != "" {
		gallery = append(gallery, sharedImage{Src: item.ImageURL, Thumb: components.Thumb(item.ImageURL), Tone: components.Tone(item.ImageLuminance)})
	}
	for _, photo := range item.Photos {
		gallery = append(gallery, sharedImage{Src: photo.ImageURL, Thumb: components.Thumb(photo.ImageURL), Tone: components.Tone(photo.Luminance)})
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

func sharedOutfitOG(view layouts.ShareView, outfit service.Outfit) layouts.OG {
	card := components.OutfitOGCard(components.OutfitOGCardInput{Outfit: outfit, Owner: layouts.OwnerLabel(view.OwnerName)})
	return layouts.OG{
		Title:       outfit.Name,
		Description: sharedOutfitOGDescription(view, outfit),
		Image:       fmt.Sprintf("%s/s/%s/og.png?v=%s", view.BaseURL, view.Token, card.Version()),
		ImageType:   "image/png",
		ImageAlt:    fmt.Sprintf("Outfit card for %s", outfit.Name),
		ImageWidth:  ogcard.Width,
		ImageHeight: ogcard.Height,
		URL:         view.URL,
	}
}

func sharedOutfitOGDescription(view layouts.ShareView, outfit service.Outfit) string {
	var parts []string
	switch n := len(outfit.Items); n {
	case 0:
	case 1:
		parts = append(parts, "1 piece")
	default:
		parts = append(parts, fmt.Sprintf("%d pieces", n))
	}
	if f := components.DominantFormality(outfit.Items); f != "" {
		parts = append(parts, service.FormalityLabel(f))
	}
	if owner := layouts.OwnerLabel(view.OwnerName); owner != "" {
		parts = append(parts, fmt.Sprintf("by %s", owner))
	}
	return strings.Join(parts, " · ")
}

type sentencePart struct {
	Text string
	Item int
}

func sharedSentence(items []service.Item) []sentencePart {
	order := sharedSentenceOrder(items)
	if len(order) == 0 {
		return nil
	}
	parts := make([]sentencePart, 0, len(order)*2+2)
	for i, idx := range order {
		text := listSeparator(i, len(order))
		if i == 0 {
			text = "Wearing "
		}
		if article := itemArticle(items[idx].Name); article != "" {
			text = fmt.Sprintf("%s%s ", text, article)
		}
		parts = append(parts, sentencePart{Text: text, Item: -1}, sentencePart{Item: idx})
	}
	return append(parts, sentencePart{Text: ".", Item: -1})
}

func sharedSentenceOrder(items []service.Item) []int {
	order := make([]int, 0, len(items))
	seen := make(map[int]bool, len(items))
	for _, row := range sharedLayRows(items) {
		for _, line := range row.Lines {
			for _, idx := range line {
				order = append(order, idx)
				seen[idx] = true
			}
		}
	}
	for i := range items {
		if !seen[i] {
			order = append(order, i)
		}
	}
	return order
}

func listSeparator(i, n int) string {
	switch {
	case i == 0:
		return ""
	case n == 2:
		return " and "
	case i == n-1:
		return ", and "
	default:
		return ", "
	}
}

var anPrefixExceptions = []string{"uni", "use", "usu", "eu", "one", "once"}

var silentHPrefixes = []string{"hour", "honest", "heir"}

func itemArticle(name string) string {
	words := strings.Fields(strings.ToLower(name))
	if len(words) == 0 || pluralWord(words[len(words)-1]) {
		return ""
	}
	first := words[0]
	for _, p := range silentHPrefixes {
		if strings.HasPrefix(first, p) {
			return "an"
		}
	}
	if !strings.ContainsRune("aeiou", rune(first[0])) {
		return "a"
	}
	for _, p := range anPrefixExceptions {
		if strings.HasPrefix(first, p) {
			return "a"
		}
	}
	return "an"
}

// Clothes named in the plural ("Jeans", "Trainers") read without an article; "Dress" and "Levi's" do not count.
func pluralWord(word string) bool {
	if len(word) < 3 || !strings.HasSuffix(word, "s") {
		return false
	}
	for _, suffix := range []string{"ss", "us", "is", "'s", "’s"} {
		if strings.HasSuffix(word, suffix) {
			return false
		}
	}
	return true
}
