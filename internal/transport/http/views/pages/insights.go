package pages

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gothreads/internal/service"
)

const (
	ghostLimit   = 10
	costRowLimit = 8
)

func spentAmounts(spend []service.CurrencySpend) []service.Money {
	amounts := make([]service.Money, 0, len(spend))
	for _, s := range spend {
		amounts = append(amounts, s.Total)
	}
	return amounts
}

func avgPerWearAmounts(spend []service.CurrencySpend) []service.Money {
	var amounts []service.Money
	for _, s := range spend {
		if cpw, ok := s.PerWear(); ok {
			amounts = append(amounts, cpw)
		}
	}
	return amounts
}

func avgPerWearHint(spend []service.CurrencySpend) string {
	if len(spend) == 0 {
		return "Needs prices and wears"
	}
	return "Wear your priced items to see this"
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func costPerWearSubtitle(row service.ItemCostPerWear) string {
	if row.Item.Price == nil {
		return fmt.Sprintf("worn %d×", row.Item.WearCount)
	}
	return fmt.Sprintf("%s %s · worn %d×", row.Item.Price.Decimal(), row.Item.Price.Currency, row.Item.WearCount)
}

func paidOffPercent(row service.CostPerWearRow) int {
	total := row.Item.WearCount + row.WearsToTarget
	if total <= 0 {
		return 0
	}
	return row.Item.WearCount * 100 / total
}

func maxCategoryWears(categories []service.CategoryCount) int {
	var maxWears int
	for _, c := range categories {
		maxWears = max(maxWears, c.Wears)
	}
	return maxWears
}

func categoryBarPercent(wears, maxWears int) int {
	if maxWears <= 0 {
		return 0
	}
	return wears * 100 / maxWears
}

func categoryFill(category string) string {
	switch category {
	case "Tops":
		return "bg-cat-tops"
	case "Bottoms":
		return "bg-cat-bottoms"
	case "Shoes":
		return "bg-cat-shoes"
	case "Outerwear":
		return "bg-cat-outerwear"
	case "Accessories":
		return "bg-cat-accessories"
	case "Dresses":
		return "bg-cat-dresses"
	default:
		return "bg-primary-light"
	}
}

func firstItems(items []service.Item, n int) []service.Item {
	return items[:min(n, len(items))]
}

func firstGhosts(ghosts []service.Ghost, n int) []service.Ghost {
	return ghosts[:min(n, len(ghosts))]
}

func ghostWornLabel(t time.Time) string {
	if t.IsZero() {
		return "never worn"
	}
	return fmt.Sprintf("last worn %s", t.Format("2 Jan 2006"))
}

func ghostOutfitURL(ghosts []service.Ghost) string {
	ids := make([]string, 0, ghostLimit)
	for _, g := range firstGhosts(ghosts, ghostLimit) {
		ids = append(ids, g.Item.ID.String())
	}
	return fmt.Sprintf("/outfits/new?items=%s", strings.Join(ids, ","))
}

func heroLead(in service.Insights) string {
	return fmt.Sprintf("You got dressed %s, wore %d of your %s", plural(in.DaysDressed, "time"), in.ItemsWorn, plural(in.TotalItems, "piece"))
}

func firstCostRows(rows []service.CostPerWearRow, n int) []service.CostPerWearRow {
	return rows[:min(n, len(rows))]
}

func reversedCostRows(rows []service.CostPerWearRow) []service.CostPerWearRow {
	out := slices.Clone(rows)
	slices.Reverse(out)
	return out
}
