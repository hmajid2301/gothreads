package pages

import (
	"fmt"
	"strings"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

const receiptNone = "—"

type outfitView struct {
	Key   string
	Label string
}

var outfitViews = []outfitView{{Key: "lay", Label: "Flat lay"}, {Key: "card", Label: "Card"}, {Key: "receipt", Label: "Receipt"}}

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
