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
	unwornLimit  = 5
	costRowLimit = 8
	daysPerWeek  = 7
)

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func stripCaption(in service.Insights) string {
	if in.Previous == nil {
		return titleCase(fmt.Sprintf("your %s", in.Range.Label()))
	}
	return fmt.Sprintf("Your %s, compared with the previous %d days", in.Range.Label(), in.RangeDays)
}

func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func daysDressedSubline(in service.Insights, s service.InboxStrip) string {
	week := fmt.Sprintf("%d of the last 7 days", s.LoggedThisWeek)
	if in.RangeDays == 0 {
		return week
	}
	return fmt.Sprintf("%d%% of days · %s", in.DaysDressed*100/in.RangeDays, week)
}

func costPerWear(in service.Insights) (service.Money, bool) {
	if in.Spend == nil {
		return service.Money{}, false
	}
	return in.Spend.PerWear()
}

func costPerWearDelta(cpw service.Money, s service.InboxStrip) (service.Money, bool) {
	if s.CostPerWearDelta == nil || s.CostPerWearDelta.Currency != cpw.Currency {
		return service.Money{}, false
	}
	return *s.CostPerWearDelta, true
}

func costPerWearEmpty(in service.Insights) string {
	if in.Spend == nil {
		return "Add prices to your items"
	}
	return fmt.Sprintf("%s, wear your priced items to see this", moneySubline(in.Spend, in.Money))
}

func costPerWearSubline(in service.Insights) string {
	if in.Spend == nil {
		return ""
	}
	line := moneySubline(in.Spend, in.Money)
	if len(in.Stats.Spend) > 1 {
		line = fmt.Sprintf("%s · %s pieces only", line, in.Spend.Total.Currency)
	}
	return line
}

func outfitRepeatSubline(r service.OutfitRepeat) string {
	return fmt.Sprintf("%s · %s", plural(r.SavedDays, "saved-outfit day"), plural(r.NewDays, "new combination"))
}

func inOutSubline(io service.InOut) string {
	net := io.Net()
	line := fmt.Sprintf("net %d", net)
	switch {
	case net > 0:
		line = fmt.Sprintf("net +%d", net)
	case net < 0:
		line = fmt.Sprintf("net −%d", -net)
	}
	if len(io.Spend) > 0 {
		line = fmt.Sprintf("%s · %s on new pieces", line, recoveredLabel(io.Spend))
	}
	return line
}

var weekdayNames = [7]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

func weekdayShort(i int) string {
	return weekdayNames[i]
}

func weekdayPercent(n int, days [7]int) int {
	return categoryBarPercent(n, slices.Max(days[:]))
}

func weekdayFill(i int, days [7]int) string {
	if days[i] == slices.Max(days[:]) {
		return "bg-primary"
	}
	return "bg-info"
}

func brandCount(row service.BrandCount, byWears bool) string {
	if byWears {
		return plural(row.Wears, "wear")
	}
	return plural(row.Pieces, "piece")
}

func weekBarFill(current bool) string {
	if current {
		return "bg-primary"
	}
	return "bg-info"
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
	currency := ""
	switch {
	case spend != nil:
		currency = spend.Total.Currency
	case len(rows) > 0:
		currency = rows[0].Cost.Currency
	default:
		return "All-time wears."
	}
	target := components.MoneyPerWear(service.Money{Minor: 100, Currency: currency})
	return fmt.Sprintf("All-time wears, after repairs and sales, each in its own currency. Paid off = under %s per wear.", target)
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

var paintChipWidths = []string{"basis-20", "basis-24", "basis-28", "basis-32", "basis-40"}

func paintChipWidth(items int, swatches []service.SwatchCount) string {
	most := 0
	for _, s := range swatches {
		most = max(most, s.Items)
	}
	if most == 0 {
		return paintChipWidths[0]
	}
	step := (items*len(paintChipWidths) + most - 1) / most
	return paintChipWidths[min(max(step, 1), len(paintChipWidths))-1]
}

func paintChipFill(name string) string {
	if class := components.SwatchClass(name); class != "" {
		return class
	}
	return "bg-swatch-grey"
}

func swatchTotal(swatches []service.SwatchCount) int {
	total := 0
	for _, s := range swatches {
		total += s.Items
	}
	return total
}

func firstItems(items []service.Item, n int) []service.Item {
	return items[:min(n, len(items))]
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
	switch {
	case g.LastWorn.IsZero() && !g.Item.CreatedAt.IsZero():
		parts = []string{fmt.Sprintf("added %s", g.Item.CreatedAt.Format("Jan 2006"))}
	case !g.LastWorn.IsZero():
		parts = []string{fmt.Sprintf("%s since last wear", plural(g.DaysUnworn, "day"))}
	}
	if g.Item.Price != nil {
		parts = append(parts, components.MoneyTotal(*g.Item.Price))
	}
	return strings.Join(parts, " · ")
}

func ghostIntro(r service.InsightsRange) string {
	if r == service.InsightsRangeAll {
		return "Never worn. Give each one a job or let it go."
	}
	return fmt.Sprintf("Not worn in the %s. Give each one a job or let it go.", r.Label())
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
