package pages

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

const receiptNone = "—"

type OutfitDetailInput struct {
	Outfit    service.Outfit
	Today     time.Time
	ShareRows []ShareLinkView
	Weather   *service.Weather
}

func outfitStatusLine(outfit service.Outfit, today time.Time) string {
	parts := []string{outfitWearHeadline(outfit, today)}
	if outfit.WornCount > 0 {
		parts = append(parts, fmt.Sprintf("%d×", outfit.WornCount))
	}
	if n := len(outfit.Items); n > 0 {
		parts = append(parts, piecesLabel(n), outfitCleanLine(outfit.Items))
	}
	return strings.Join(parts, " · ")
}

func piecesLabel(n int) string {
	if n == 1 {
		return "1 piece"
	}
	return fmt.Sprintf("%d pieces", n)
}

func outfitCleanLine(items []service.Item) string {
	dirty := 0
	for _, item := range items {
		if itemDueForWash(item) {
			dirty++
		}
	}
	switch {
	case dirty == 0:
		return "all clean"
	case dirty == 1 && len(items) == 1:
		return "needs a wash"
	case dirty == len(items):
		return "all need a wash"
	default:
		return fmt.Sprintf("all clean except %d", dirty)
	}
}

func OutfitNeedsWeather(items []service.Item) bool {
	return len(items) > 0 && len(awayPieces(items)) == 0 && !slices.ContainsFunc(items, service.IsOutdoorLayer)
}

func outfitNudge(items []service.Item, weather *service.Weather) string {
	if away := awayPieces(items); len(away) > 0 {
		return awayNudge(away)
	}
	if weather == nil || !weather.Wet() || !OutfitNeedsWeather(items) {
		return ""
	}
	for _, item := range items {
		if item.Category == "Outerwear" {
			return fmt.Sprintf("%s today: the %s will get wet", weather.Badge(), item.Name)
		}
	}
	return fmt.Sprintf("%s today: nothing here keeps the rain off", weather.Badge())
}

func awayPieces(items []service.Item) []service.Item {
	var away []service.Item
	for _, item := range items {
		if item.InWash || item.AtRepair {
			away = append(away, item)
		}
	}
	return away
}

func awayNudge(away []service.Item) string {
	first := away[0]
	line := fmt.Sprintf("🧺 %s is in the wash", first.Name)
	if !first.InWash {
		line = fmt.Sprintf("🧵 %s is at repair", first.Name)
	}
	switch more := len(away) - 1; {
	case more == 1:
		return fmt.Sprintf("%s, plus 1 more piece away", line)
	case more > 1:
		return fmt.Sprintf("%s, plus %d more pieces away", line, more)
	}
	return line
}

var outfitViews = []components.Tab{{Label: "Flat lay", Key: "lay", Active: true}, {Label: "Card", Key: "card"}, {Label: "Receipt", Key: "receipt"}, {Label: "Head to toe", Key: "stack"}}

type stackPiece struct {
	Item  service.Item
	Label string
	Tag   string
	Tilt  string
}

type stackRow struct {
	Pieces []stackPiece
	Z      string
	Size   string
}

var (
	stackTilts  = []string{"motion-safe:-rotate-3", "motion-safe:rotate-2", "motion-safe:-rotate-1", "motion-safe:rotate-3"}
	stackZ      = []string{"z-0", "z-10", "z-20", "z-30", "z-40"}
	stackLabels = []string{"head", "outer layer", "top", "legs", "socks", "feet", "extra"}
	stackTags   = []string{
		"bg-highlight text-ink",
		"bg-primary text-ink",
		"bg-accent text-ink",
		"bg-info text-ink",
		"bg-highlight text-ink",
		"bg-secondary text-ink",
		"bg-accent text-ink",
	}
	// Layers from service.FlatLayLayer share a body band: outerwear sits beside the top, socks beside the shoes.
	stackBands = []int{0, 1, 1, 2, 3, 3, 4}
	// One size per band for a lone piece, then a smaller one when the band holds several.
	stackSizes = [][2]string{
		{"w-24 sm:w-28", "w-20 sm:w-24"},
		{"w-40 sm:w-48", "w-32 sm:w-40"},
		{"w-40 sm:w-44", "w-32 sm:w-36"},
		{"w-28 sm:w-32", "w-24 sm:w-28"},
		{"w-24", "w-20"},
	}
)

func stackRows(items []service.Item) []stackRow {
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b service.Item) int {
		return cmp.Compare(service.FlatLayLayer(a), service.FlatLayLayer(b))
	})

	var rows []stackRow
	var bands []int
	for i, item := range sorted {
		layer := service.FlatLayLayer(item)
		band := stackBands[layer]
		if len(bands) == 0 || bands[len(bands)-1] != band {
			rows = append(rows, stackRow{Z: stackZ[len(rows)%len(stackZ)]})
			bands = append(bands, band)
		}
		label := stackLabels[layer]
		if item.Category == "Dresses" {
			label = "dress"
		}
		row := &rows[len(rows)-1]
		row.Pieces = append(row.Pieces, stackPiece{Item: item, Label: label, Tag: stackTags[layer], Tilt: stackTilts[i%len(stackTilts)]})
	}
	for i, band := range bands {
		rows[i].Size = stackSizes[band][min(len(rows[i].Pieces), 2)-1]
	}
	return rows
}

func stackTagSide(overlap bool) string {
	if overlap {
		return "-right-2"
	}
	return "-left-2"
}

func receiptWornLine(outfit service.Outfit) string {
	if outfit.LastWorn.IsZero() {
		return "Not worn yet"
	}
	return fmt.Sprintf("Last worn %s", outfit.LastWorn.Format("Mon 2 Jan 2006"))
}

func receiptLineDetail(line service.OutfitCostLine) string {
	price := receiptNone
	if line.Priced {
		price = components.MoneyTotal(service.Money{Minor: max(line.Net.Net.Minor, 0), Currency: line.Net.Net.Currency})
	}
	return fmt.Sprintf("%s · worn %d×", price, line.Item.WearCount)
}

func receiptLinePerWear(line service.OutfitCostLine) string {
	if !line.HasPerWear {
		return receiptNone
	}
	return components.MoneyPerWear(line.PerWear)
}

func receiptTotal(cost service.OutfitCost) string {
	if len(cost.Totals) == 0 {
		return receiptNone
	}
	parts := make([]string, len(cost.Totals))
	for i, t := range cost.Totals {
		parts[i] = components.MoneyTotal(t.Cost)
	}
	return strings.Join(parts, " + ")
}

func receiptFooter(outfit service.Outfit) string {
	if outfit.WornCount == 0 {
		return "Wear it to start the count"
	}
	return fmt.Sprintf("Thanks for re-wearing ♻ · worn %d×", outfit.WornCount)
}
