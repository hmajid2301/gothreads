package service

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service/formality"
)

const (
	RuleStuckWash = "stuck_wash"
	RuleNeverWorn = "never_worn"
	RuleHighCPW   = "high_cpw"
	RuleRepairDue  = "repair_due"
	RuleSpendSpike = "spend_spike"
	RuleColdSnap   = "cold_snap"

	stuckWashDays     = 5
	neverWornDays     = 30
	highCPWMinor      = 2000
	highCPWMaxRecent  = 3
	highCPWWindowDays = 90
	planAheadDays     = 14
	insightsPerRule   = 2
	highCPWCap        = 1
	insightsMax       = 7
	minorPerMajor     = 100
	wholeMoneyFrom    = 10 * minorPerMajor
	daysPerMonth      = 30.44
	daysPerYear       = 365.25

	dayLabel = "Mon 2 Jan"
	isoDay   = "2006-01-02"
)

var ErrInsightNotFound = errors.New("insight not found")

type ItemRef struct {
	ID       uuid.UUID
	Name     string
	Category string
	ImageURL string
	Note     string
}

type InsightFact struct {
	Label string
	Value string
}

type InsightAction struct {
	Label           string
	Href            string
	Post            string
	Modal           string
	Record          string
	ClearsOnSuccess bool
}

type Insight struct {
	Key      string
	Rule     string
	Headline string
	Evidence string
	Badge    string
	Why      string
	Items    []ItemRef
	Facts    []InsightFact
	Action   InsightAction
	LastCold *ColdHistory
}

type RuleInput struct {
	Today     time.Time
	Location  *time.Location
	Items     []Item
	ItemWears []ItemWear
	Planned   []OutfitDay
	Archived  []Item
	Repairs   []Repair
	Forecast  map[string]Weather
	// Only loaded when the forecast has a cold candidate.
	RecordedWeather map[time.Time]RecordedWeather
}

var insightRuleFuncs = map[string]func(RuleInput) []Insight{
	RuleStuckWash:  stuckWash,
	RuleHighCPW:    highCPW,
	RuleNeverWorn:  neverWorn,
	RuleRepairDue:  repairDue,
	RuleSpendSpike: spendSpike,
	RuleColdSnap:   coldSnap,
}

func InsightRuleLabel(rule string) string {
	switch rule {
	case RuleStuckWash:
		return "In the wash"
	case RuleNeverWorn:
		return "Never worn"
	case RuleHighCPW:
		return "Cost per wear"
	case RuleRepairDue:
		return "Repairs"
	case RuleSpendSpike:
		return "Spending"
	case RuleColdSnap:
		return "Cold snap"
	default:
		return "Insight"
	}
}

func runRules(in RuleInput) []Insight {
	var out []Insight
	for _, rule := range InsightRules {
		if fn, ok := insightRuleFuncs[rule]; ok {
			out = append(out, fn(in)...)
		}
	}
	return out
}

func capInsights(all []Insight, suppressed map[string]bool) []Insight {
	ordered := slices.Clone(all)
	slices.SortStableFunc(ordered, func(a, b Insight) int {
		return cmp.Compare(boolRank(a.Rule == RuleHighCPW), boolRank(b.Rule == RuleHighCPW))
	})
	perRule := map[string]int{}
	var out []Insight
	for _, c := range ordered {
		if suppressed[c.Key] || perRule[c.Rule] >= rulePerCap(c.Rule) {
			continue
		}
		perRule[c.Rule]++
		out = append(out, c)
		if len(out) == insightsMax {
			break
		}
	}
	return out
}

func rulePerCap(rule string) int {
	if rule == RuleHighCPW {
		return highCPWCap
	}
	return insightsPerRule
}

func stuckWash(in RuleInput) []Insight {
	type stuck struct {
		item Item
		day  time.Time
	}
	var found []stuck
	for _, item := range in.Items {
		if item.Archived || !item.InWash || item.InWashSince == nil {
			continue
		}
		day := clock.TodayAt(*item.InWashSince, in.location())
		if daysBetween(day, in.Today) >= stuckWashDays {
			found = append(found, stuck{item: item, day: day})
		}
	}
	if len(found) == 0 {
		return nil
	}
	slices.SortFunc(found, func(a, b stuck) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.item.Name, b.item.Name)) })

	oldest, newest := found[0].day, found[len(found)-1].day
	refs := make([]ItemRef, len(found))
	for i, s := range found {
		refs[i] = itemRef(s.item, plural(daysBetween(s.day, in.Today), "day"))
	}
	card := Insight{
		Key:      fmt.Sprintf("%s:%s", RuleStuckWash, oldest.Format(isoDay)),
		Rule:     RuleStuckWash,
		Badge:    fmt.Sprint(len(found)),
		Why:      fmt.Sprintf("These went into the wash %d or more days ago and haven't been marked washed. You might just have forgotten to mark them.", stuckWashDays),
		Items:    refs,
		Action:   InsightAction{Label: "Mark all washed", Post: "/items/bulk", Record: "marked_washed", ClearsOnSuccess: true},
		Evidence: fmt.Sprintf("Oldest since %s", oldest.Format(dayLabel)),
		Headline: fmt.Sprintf("%d things have been in the wash for %d+ days", len(found), daysBetween(newest, in.Today)),
	}
	if len(found) == 1 {
		card.Headline = fmt.Sprintf("%s has been in the wash for %s", found[0].item.Name, plural(daysBetween(oldest, in.Today), "day"))
		card.Evidence = fmt.Sprintf("Since %s", oldest.Format(dayLabel))
		card.Action.Label = "Mark washed"
	}
	return []Insight{card}
}

func neverWorn(in RuleInput) []Insight {
	type ghost struct {
		item Item
		days int
	}
	var found []ghost
	for _, item := range in.Items {
		if item.Archived || item.IsDraft || item.WearCount > 0 {
			continue
		}
		if days := daysBetween(ownedSince(item, in.location()), in.Today); days >= neverWornDays {
			found = append(found, ghost{item: item, days: days})
		}
	}
	slices.SortFunc(found, func(a, b ghost) int { return cmp.Or(cmp.Compare(b.days, a.days), cmp.Compare(a.item.Name, b.item.Name)) })

	out := make([]Insight, 0, len(found))
	for _, g := range found {
		verb := "added"
		if g.item.AcquiredOn != nil {
			verb = "bought"
		}
		facts := []InsightFact{{Label: "Owned for", Value: humanAge(g.days)}, {Label: "Wears", Value: "0"}}
		if g.item.Price != nil {
			facts = append(facts, InsightFact{Label: "Price", Value: insightMoney(*g.item.Price)})
		}
		out = append(out, Insight{
			Key:      fmt.Sprintf("%s:%s", RuleNeverWorn, g.item.ID),
			Rule:     RuleNeverWorn,
			Headline: fmt.Sprintf("%s hasn't been worn yet", g.item.Name),
			Evidence: fmt.Sprintf("%s %s ago", verb, humanAge(g.days)),
			Badge:    "0×",
			Why:      fmt.Sprintf("Pieces you've owned for %d days or more and never worn.", neverWornDays),
			Items:    []ItemRef{itemRef(g.item, "")},
			Facts:    facts,
			Action:   styleIt(g.item),
		})
	}
	return out
}

func highCPW(in RuleInput) []Insight {
	windowStart := in.Today.AddDate(0, 0, -(highCPWWindowDays - 1))
	recent := map[uuid.UUID]int{}
	for _, w := range in.ItemWears {
		if !w.WornOn.Before(windowStart) && !w.WornOn.After(in.Today) {
			recent[w.ItemID]++
		}
	}
	byID := make(map[uuid.UUID]Item, len(in.Items))
	for _, item := range in.Items {
		byID[item.ID] = item
	}

	var found []ItemCostPerWear
	for _, item := range in.Items {
		if item.Archived || item.IsDraft || recent[item.ID] > highCPWMaxRecent {
			continue
		}
		net, ok := ItemNetCost(item)
		if !ok {
			continue
		}
		cost, ok := net.PerWear(item.WearCount)
		if !ok || cost.Minor < highCPWMinor {
			continue
		}
		found = append(found, ItemCostPerWear{Item: item, Cost: cost, Net: net})
	}
	slices.SortFunc(found, func(a, b ItemCostPerWear) int {
		return cmp.Or(cmp.Compare(b.Cost.Minor, a.Cost.Minor), cmp.Compare(a.Item.Name, b.Item.Name))
	})

	out := make([]Insight, 0, len(found))
	for _, c := range found {
		card := Insight{
			Key:      fmt.Sprintf("%s:%s:%s", RuleHighCPW, c.Item.ID, in.Today.Format("2006-01")),
			Rule:     RuleHighCPW,
			Headline: fmt.Sprintf("%s costs %s a wear", c.Item.Name, insightMoney(c.Cost)),
			Evidence: recentWears(recent[c.Item.ID]),
			Badge:    cmp.Or(currencySymbol(c.Cost.Currency), c.Cost.Currency),
			Why: fmt.Sprintf("Priced pieces costing %s or more a wear that you've worn %d times or fewer in the last %d days.",
				insightMoney(Money{Minor: highCPWMinor, Currency: c.Cost.Currency}), highCPWMaxRecent, highCPWWindowDays),
			Items: []ItemRef{itemRef(c.Item, "")},
			Facts: []InsightFact{
				{Label: "Net cost", Value: insightMoney(c.Net.Net)},
				{Label: "Wears", Value: fmt.Sprint(c.Item.WearCount)},
				{Label: "Per wear", Value: insightMoney(c.Cost)},
				{Label: fmt.Sprintf("Last %d days", highCPWWindowDays), Value: plural(recent[c.Item.ID], "wear")},
			},
			Action: styleIt(c.Item),
		}
		if day, ok := matchingDay(in, plannedFor{Item: c.Item, ByID: byID}); ok {
			card.Evidence = fmt.Sprintf("%s day on %s", formality.Label(c.Item.Formality), day.Format(dayLabel))
			card.Action = InsightAction{Label: "Plan it", Href: fmt.Sprintf("/calendar?date=%s", day.Format(isoDay)), Record: "planned", ClearsOnSuccess: true}
		}
		out = append(out, card)
	}
	return out
}

type plannedFor struct {
	Item Item
	ByID map[uuid.UUID]Item
}

func matchingDay(in RuleInput, p plannedFor) (time.Time, bool) {
	item, byID := p.Item, p.ByID
	if item.Formality == "" {
		return time.Time{}, false
	}
	last := in.Today.AddDate(0, 0, planAheadDays-1)
	days := slices.Clone(in.Planned)
	slices.SortStableFunc(days, func(a, b OutfitDay) int { return a.Day.Compare(b.Day) })
	for _, d := range days {
		if d.Status != OutfitDayPlanned || d.Day.Before(in.Today) || d.Day.After(last) {
			continue
		}
		if slices.ContainsFunc(d.Items, func(i Item) bool { return i.ID == item.ID }) {
			continue
		}
		if dayFormality(d, byID) == item.Formality {
			return d.Day, true
		}
	}
	return time.Time{}, false
}

func dayFormality(d OutfitDay, byID map[uuid.UUID]Item) string {
	for _, o := range d.Occasions {
		if f, ok := formality.Parse(o.Name); ok {
			return f
		}
	}
	best, bestRank := "", -1
	for _, i := range d.Items {
		f := cmp.Or(byID[i.ID].Formality, i.Formality)
		if rank, ok := formality.Rank(f); ok && rank > bestRank {
			best, bestRank = f, rank
		}
	}
	return best
}

func styleIt(item Item) InsightAction {
	return InsightAction{Label: "Style it", Href: fmt.Sprintf("/outfits/new?items=%s", item.ID), Record: "styled", ClearsOnSuccess: true}
}

func recentWears(n int) string {
	if n == 0 {
		return fmt.Sprintf("No wears in the last %d days", highCPWWindowDays)
	}
	return fmt.Sprintf("%s in the last %d days", plural(n, "wear"), highCPWWindowDays)
}

func itemRef(item Item, note string) ItemRef {
	return ItemRef{ID: item.ID, Name: item.Name, Category: item.Category, ImageURL: item.ImageURL, Note: note}
}

func ownedSince(item Item, loc *time.Location) time.Time {
	if item.AcquiredOn != nil {
		y, m, d := item.AcquiredOn.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return clock.TodayAt(item.CreatedAt, loc)
}

func daysBetween(from, to time.Time) int {
	return int(to.Sub(from).Hours() / hoursPerDay)
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func humanAge(days int) string {
	if float64(days) < daysPerMonth {
		return plural(days, "day")
	}
	if months := int(math.Round(float64(days) / daysPerMonth)); months < monthsPerYear {
		return plural(months, "month")
	}
	return plural(max(1, int(math.Round(float64(days)/daysPerYear))), "year")
}

func insightMoney(m Money) string {
	sign, minor := "", m.Minor
	if minor < 0 {
		sign, minor = "-", -minor
	}
	amount := fmt.Sprintf("%d.%02d", minor/minorPerMajor, minor%minorPerMajor)
	if minor >= wholeMoneyFrom || minor%minorPerMajor == 0 {
		amount = fmt.Sprint((minor + minorPerMajor/2) / minorPerMajor)
	}
	if symbol := currencySymbol(m.Currency); symbol != "" {
		return fmt.Sprintf("%s%s%s", sign, symbol, amount)
	}
	return fmt.Sprintf("%s%s %s", sign, amount, m.Currency)
}

func currencySymbol(currency string) string {
	switch currency {
	case "GBP":
		return "£"
	case "EUR":
		return "€"
	case "USD":
		return "$"
	default:
		return ""
	}
}

func (in RuleInput) location() *time.Location {
	if in.Location == nil {
		return time.UTC
	}
	return in.Location
}
