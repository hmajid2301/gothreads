package pages

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

const receiptNone = "—"

type outfitView struct {
	Key   string
	Label string
}

var outfitViews = []outfitView{{Key: "lay", Label: "Flat lay"}, {Key: "card", Label: "Card"}, {Key: "receipt", Label: "Receipt"}, {Key: "stack", Label: "Head to toe"}}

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
