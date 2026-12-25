package pages

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

const (
	ghostLimit   = 9
	costRowLimit = 8
	podiumSize   = 3
	daysPerWeek  = 7
)

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func heroDays(in service.Insights) string {
	if in.RangeDays == 0 {
		return plural(in.DaysDressed, "day")
	}
	return fmt.Sprintf("%d of %d days", in.DaysDressed, in.RangeDays)
}

func heroPieces(in service.Insights) string {
	return fmt.Sprintf("and reached for %d of your %s.", in.ItemsWorn, plural(in.TotalItems, "piece"))
}

func signedDelta(cur, prev int, unit string) (string, bool, bool) {
	d := cur - prev
	if d == 0 {
		return "", false, false
	}
	abs := max(d, -d)
	label := fmt.Sprintf("%d", abs)
	if unit != "" {
		label = plural(abs, unit)
	}
	if d > 0 {
		return fmt.Sprintf("▲ %s", label), true, true
	}
	return fmt.Sprintf("▼ %s", label), true, false
}

func daysDelta(in service.Insights) (string, bool, bool) {
	if in.Previous == nil {
		return "", false, false
	}
	return signedDelta(in.DaysDressed, in.Previous.DaysDressed, "")
}

func closetDelta(in service.Insights) (string, bool, bool) {
	if in.Previous == nil {
		return "", false, false
	}
	return signedDelta(in.ClosetInUse, in.Previous.ClosetInUse, "pt")
}

func previousDaysLabel(in service.Insights) (string, bool) {
	if in.Previous == nil {
		return "", false
	}
	d := in.DaysDressed - in.Previous.DaysDressed
	switch {
	case d > 0:
		return fmt.Sprintf("▲ %s more than last period", plural(d, "day")), true
	case d < 0:
		return fmt.Sprintf("▼ %s fewer than last period", plural(-d, "day")), true
	default:
		return "", false
	}
}

func weekBarPercent(days int) int {
	return min(days, daysPerWeek) * 100 / daysPerWeek
}

func costPerWearSubtitle(row service.ItemCostPerWear) string {
	if row.Item.Price == nil {
		return fmt.Sprintf("worn %d×", row.Item.WearCount)
	}
	return fmt.Sprintf("net %s · worn %d×", components.MoneyTotal(row.Net.Net), row.Item.WearCount)
}

func excludedText(net service.NetCost) string {
	parts := make([]string, len(net.Excluded))
	for i, e := range net.Excluded {
		parts[i] = e.String()
	}
	return strings.Join(parts, "; ")
}

func moneySubline(spend *service.CurrencySpend, money *service.CurrencyMoney) string {
	if money == nil {
		return fmt.Sprintf("%s spent", components.MoneyTotal(spend.Total))
	}
	line := fmt.Sprintf("%s spent", components.MoneyTotal(money.Spent))
	if money.Recovered.Minor > 0 {
		line = fmt.Sprintf("%s · %s recovered", line, components.MoneyTotal(money.Recovered))
	}
	return line
}

func leftCostLabel(left service.LeftItem) string {
	if left.Net == nil {
		return "no price"
	}
	label := fmt.Sprintf("net %s", components.MoneyTotal(left.Net.Net))
	if left.Net.Profit() {
		label = fmt.Sprintf("%s (profit)", label)
	}
	if left.PerWear != nil {
		label = fmt.Sprintf("%s · %s/wear", label, components.MoneyPerWear(*left.PerWear))
	}
	return label
}

func paidOffCopy(rows []service.CostPerWearRow, spend *service.CurrencySpend) string {
	switch {
	case spend != nil:
		return fmt.Sprintf("All-time wears, after repairs and sales. Paid off = under 1.00 %s per wear.", spend.Total.Currency)
	case len(rows) > 0:
		return fmt.Sprintf("All-time wears, after repairs and sales. Paid off = under 1.00 %s per wear.", rows[0].Cost.Currency)
	default:
		return "All-time wears."
	}
}

func isBest(row service.CostPerWearRow, best *service.ItemCostPerWear) bool {
	return best != nil && best.Item.ID == row.Item.ID
}

func costRowClass(row service.CostPerWearRow, best *service.ItemCostPerWear) string {
	if isBest(row, best) {
		return "bg-highlight text-ink"
	}
	return "text-foreground"
}

func costCardClass(row service.CostPerWearRow, best *service.ItemCostPerWear) string {
	if isBest(row, best) {
		return "bg-highlight text-ink -mx-2 rounded-xl px-2"
	}
	return "text-foreground"
}

func podiumStepHeight(rank int) string {
	if rank == 2 {
		return "h-14"
	}
	return "h-10"
}

func paidOffPercent(row service.CostPerWearRow) int {
	total := row.Item.WearCount + row.WearsToTarget
	if total <= 0 {
		return 0
	}
	return row.Item.WearCount * 100 / total
}

func categoryBarPercent(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	return part * 100 / whole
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

func occasionFill(i int) string {
	fills := []string{"bg-primary", "bg-secondary", "bg-accent", "bg-info", "bg-highlight", "bg-cat-dresses"}
	return fills[i%len(fills)]
}

func occasionSharePercent(count int, counts []service.OccasionCount) int {
	total := 0
	for _, c := range counts {
		total += c.Count
	}
	return categoryBarPercent(count, total)
}

type swatchSegment struct {
	Stroke string
	Dash   string
	Offset string
}

func swatchStroke(name string) string {
	if class := components.SwatchClass(name); class != "" && strings.HasPrefix(class, "bg-") {
		return "stroke-" + strings.TrimPrefix(class, "bg-")
	}
	switch name {
	case "Pattern":
		return "stroke-swatch-pattern"
	case "Stripes":
		return "stroke-swatch-stripes"
	default:
		return "stroke-swatch-grey"
	}
}

func swatchSegments(swatches []service.SwatchCount) []swatchSegment {
	total := 0
	for _, s := range swatches {
		total += s.Items
	}
	segs := make([]swatchSegment, 0, len(swatches))
	cum := 0.0
	for _, s := range swatches {
		pct := float64(s.Items) / float64(total) * 100
		segs = append(segs, swatchSegment{
			Stroke: swatchStroke(s.Swatch),
			Dash:   fmt.Sprintf("%.2f %.2f", pct, 100-pct),
			Offset: fmt.Sprintf("%.2f", 25-cum),
		})
		cum += pct
	}
	return segs
}

func swatchTotal(swatches []service.SwatchCount) int {
	total := 0
	for _, s := range swatches {
		total += s.Items
	}
	return total
}

func podiumOrder(rank int) string {
	switch rank {
	case 1:
		return "order-2"
	case 2:
		return "order-1"
	default:
		return "order-3"
	}
}

func podiumTile(rank int) string {
	switch rank {
	case 1:
		return "h-20 w-20"
	case 2:
		return "h-16 w-16"
	default:
		return "h-14 w-14"
	}
}

func firstItems(items []service.Item, n int) []service.Item {
	return items[:min(n, len(items))]
}

func firstItemCounts(rows []service.ItemCount, n int) []service.ItemCount {
	return rows[:min(n, len(rows))]
}

func firstOutfitCounts(rows []service.OutfitCount, n int) []service.OutfitCount {
	return rows[:min(n, len(rows))]
}

func firstGhosts(ghosts []service.Ghost, n int) []service.Ghost {
	return ghosts[:min(n, len(ghosts))]
}

func firstCostRows(rows []service.CostPerWearRow, n int) []service.CostPerWearRow {
	return rows[:min(n, len(rows))]
}

func reversedCostRows(rows []service.CostPerWearRow) []service.CostPerWearRow {
	out := slices.Clone(rows)
	slices.Reverse(out)
	return out
}

func ghostWornLabel(t time.Time) string {
	if t.IsZero() {
		return "never worn"
	}
	return fmt.Sprintf("last worn %s", t.Format("2 Jan 2006"))
}

func ghostSubtitle(g service.Ghost) string {
	parts := []string{ghostWornLabel(g.LastWorn)}
	if g.LastWorn.IsZero() && !g.Item.CreatedAt.IsZero() {
		parts = []string{fmt.Sprintf("added %s", g.Item.CreatedAt.Format("Jan 2006"))}
	}
	if g.Item.Price != nil {
		parts = append(parts, fmt.Sprintf("%s %s", g.Item.Price.Decimal(), g.Item.Price.Currency))
	}
	return strings.Join(parts, " · ")
}

func ghostIntro(r service.InsightsRange) string {
	if r == service.InsightsRangeAll {
		return "Never worn. Give each one a job or let it go."
	}
	return fmt.Sprintf("Not worn in the %s. Give each one a job or let it go.", r.Label())
}

func ghostTeaser(neverWorn int) string {
	if neverWorn == 0 {
		return "Triage them below"
	}
	return fmt.Sprintf("%d never worn · triage below", neverWorn)
}

func splitGhosts(ghosts []service.Ghost) (never, dormant []service.Ghost) {
	for _, g := range ghosts {
		if g.LastWorn.IsZero() {
			never = append(never, g)
		} else {
			dormant = append(dormant, g)
		}
	}
	return never, dormant
}

func ghostDefaultGroup(never []service.Ghost) string {
	if len(never) > 0 {
		return "never"
	}
	return "dormant"
}

func hasSeasonData(seasons []service.SeasonFavourites) bool {
	return slices.ContainsFunc(seasons, func(s service.SeasonFavourites) bool { return s.Days > 0 })
}

func currentSeason(seasons []service.SeasonFavourites) string {
	for _, s := range seasons {
		if s.Current {
			return s.Season
		}
	}
	return service.SeasonWinter
}

func seasonEmoji(season string) string {
	switch season {
	case service.SeasonWinter:
		return "❄️"
	case service.SeasonSpring:
		return "🌱"
	case service.SeasonSummer:
		return "☀️"
	default:
		return "🍂"
	}
}

func seasonFill(season string) string {
	switch season {
	case service.SeasonWinter:
		return "bg-info"
	case service.SeasonSpring:
		return "bg-secondary"
	case service.SeasonSummer:
		return "bg-highlight"
	default:
		return "bg-primary"
	}
}

func joinItemNames(items []service.Item) string {
	names := make([]string, 0, len(items))
	for _, i := range items {
		names = append(names, i.Name)
	}
	return strings.Join(names, " · ")
}
