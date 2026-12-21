package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

type ItemWear struct {
	ItemID uuid.UUID
	WornOn time.Time
}

type OutfitWear struct {
	OutfitID uuid.UUID
	WornOn   time.Time
}

type InsightsRange string

const (
	InsightsRange30d  InsightsRange = "30d"
	InsightsRange90d  InsightsRange = "90d"
	InsightsRangeYear InsightsRange = "year"
	InsightsRangeAll  InsightsRange = "all"

	insightsTopN      = 5
	costPerWearTarget = 100
	minPairCoWears    = 2
	percent           = 100
)

var InsightsRanges = []InsightsRange{InsightsRange30d, InsightsRange90d, InsightsRangeYear, InsightsRangeAll}

func ParseInsightsRange(s string) InsightsRange {
	r := InsightsRange(s)
	if slices.Contains(InsightsRanges, r) {
		return r
	}
	return InsightsRange90d
}

func (r InsightsRange) Since(today time.Time) time.Time {
	switch r {
	case InsightsRange30d:
		return today.AddDate(0, 0, -29)
	case InsightsRangeYear:
		return today.AddDate(0, 0, -364)
	case InsightsRangeAll:
		return time.Time{}
	default:
		return today.AddDate(0, 0, -89)
	}
}

func (r InsightsRange) Label() string {
	switch r {
	case InsightsRange30d:
		return "last 30 days"
	case InsightsRangeYear:
		return "last year"
	case InsightsRangeAll:
		return "all time"
	default:
		return "last 90 days"
	}
}

func (r InsightsRange) Short() string {
	switch r {
	case InsightsRange30d:
		return "30d"
	case InsightsRangeYear:
		return "Year"
	case InsightsRangeAll:
		return "All"
	default:
		return "90d"
	}
}

type BuildInsightsInput struct {
	Today       time.Time
	Range       InsightsRange
	Items       []Item
	Outfits     []Outfit
	ItemWears   []ItemWear
	OutfitWears []OutfitWear
	LastWorn    map[uuid.UUID]time.Time
}

type Insights struct {
	Range           InsightsRange
	Since           time.Time
	AvgOutfit       float64
	Spend           *CurrencySpend
	DaysDressed     int
	Wears           int
	ItemsWorn       int
	TotalItems      int
	ClosetInUse     int
	Streak          int
	BestStreak      int
	Stats           WardrobeStats
	DueCount        int
	MostWornItems   []ItemCount
	MostWornOutfits []OutfitCount
	BestValue       *ItemCostPerWear
	Neglected       *Ghost
	CostPerWear     []CostPerWearRow
	Ghosts          []Ghost
	Facts           Facts
	Categories      []CategoryCount
}

type ItemCount struct {
	Item     Item
	Wears    int
	LastWorn time.Time
}

type OutfitCount struct {
	Outfit   Outfit
	Wears    int
	LastWorn time.Time
}

type Ghost struct {
	Item     Item
	LastWorn time.Time
}

type CostPerWearRow struct {
	ItemCostPerWear
	WearsToTarget int
	PaidOff       bool
}

type Facts struct {
	FavouriteItemsPct int
	FavouriteWearsPct int
	HasFavourites     bool
	BusiestWeekday    time.Weekday
	HasWeekday        bool
	TopColour         string
	PairA             *Item
	PairB             *Item
	PairCount         int
}

func BuildInsights(in BuildInsightsInput) Insights {
	items := activeItems(in.Items)
	byID := make(map[uuid.UUID]Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	since := in.Range.Since(in.Today)
	var wears []ItemWear
	for _, w := range in.ItemWears {
		if _, ok := byID[w.ItemID]; ok && !w.WornOn.Before(since) {
			wears = append(wears, w)
		}
	}
	var outfitWears []OutfitWear
	for _, w := range in.OutfitWears {
		if !w.WornOn.Before(since) {
			outfitWears = append(outfitWears, w)
		}
	}

	out := Insights{
		Range:      in.Range,
		Since:      since,
		Wears:      len(wears),
		TotalItems: len(items),
		Stats:      SummarizeWardrobe(items),
		DueCount:   len(DueForWash(items, len(items))),
	}

	days := map[time.Time]bool{}
	for _, w := range wears {
		days[w.WornOn] = true
	}
	for _, w := range outfitWears {
		days[w.WornOn] = true
	}
	out.DaysDressed = len(days)
	out.AvgOutfit = avgOutfit(wears)
	out.Spend = dominantSpend(items, out.Stats.Spend)
	out.Streak, out.BestStreak = streaks(days, in.Today)

	out.MostWornItems = rankItems(wears, byID)
	out.ItemsWorn = len(out.MostWornItems)
	if out.TotalItems > 0 {
		out.ClosetInUse = out.ItemsWorn * percent / out.TotalItems
	}
	if len(out.MostWornItems) > insightsTopN {
		out.MostWornItems = out.MostWornItems[:insightsTopN]
	}
	out.MostWornOutfits = rankOutfits(outfitWears, in.Outfits)

	out.CostPerWear = costPerWearRows(items)
	out.BestValue = bestValue(items)
	out.Ghosts = ghosts(items, wears, in.LastWorn)
	out.Neglected = neglected(out.Ghosts)
	out.Facts = facts(items, wears, byID)
	out.Categories = rangeCategories(items, wears, byID)
	return out
}

func activeItems(items []Item) []Item {
	active := make([]Item, 0, len(items))
	for _, item := range items {
		if !item.Archived {
			active = append(active, item)
		}
	}
	return active
}

func streaks(days map[time.Time]bool, today time.Time) (current, best int) {
	cursor := today
	if !days[cursor] {
		cursor = cursor.AddDate(0, 0, -1)
	}
	for days[cursor] {
		current++
		cursor = cursor.AddDate(0, 0, -1)
	}

	sorted := make([]time.Time, 0, len(days))
	for d := range days {
		sorted = append(sorted, d)
	}
	slices.SortFunc(sorted, func(a, b time.Time) int { return a.Compare(b) })
	run := 0
	for i, d := range sorted {
		if i > 0 && sorted[i-1].AddDate(0, 0, 1).Equal(d) {
			run++
		} else {
			run = 1
		}
		best = max(best, run)
	}
	return current, best
}

func rankItems(wears []ItemWear, byID map[uuid.UUID]Item) []ItemCount {
	counts := map[uuid.UUID]*ItemCount{}
	for _, w := range wears {
		c, ok := counts[w.ItemID]
		if !ok {
			c = &ItemCount{Item: byID[w.ItemID]}
			counts[w.ItemID] = c
		}
		c.Wears++
		if w.WornOn.After(c.LastWorn) {
			c.LastWorn = w.WornOn
		}
	}
	ranked := make([]ItemCount, 0, len(counts))
	for _, c := range counts {
		ranked = append(ranked, *c)
	}
	slices.SortFunc(ranked, func(a, b ItemCount) int {
		return cmp.Or(cmp.Compare(b.Wears, a.Wears), b.LastWorn.Compare(a.LastWorn), cmp.Compare(a.Item.Name, b.Item.Name))
	})
	return ranked
}

func rankOutfits(wears []OutfitWear, outfits []Outfit) []OutfitCount {
	byID := make(map[uuid.UUID]Outfit, len(outfits))
	for _, o := range outfits {
		byID[o.ID] = o
	}
	counts := map[uuid.UUID]*OutfitCount{}
	for _, w := range wears {
		outfit, ok := byID[w.OutfitID]
		if !ok {
			continue
		}
		c, ok := counts[w.OutfitID]
		if !ok {
			c = &OutfitCount{Outfit: outfit}
			counts[w.OutfitID] = c
		}
		c.Wears++
		if w.WornOn.After(c.LastWorn) {
			c.LastWorn = w.WornOn
		}
	}
	ranked := make([]OutfitCount, 0, len(counts))
	for _, c := range counts {
		ranked = append(ranked, *c)
	}
	slices.SortFunc(ranked, func(a, b OutfitCount) int {
		return cmp.Or(cmp.Compare(b.Wears, a.Wears), b.LastWorn.Compare(a.LastWorn), cmp.Compare(a.Outfit.Name, b.Outfit.Name))
	})
	if len(ranked) > insightsTopN {
		ranked = ranked[:insightsTopN]
	}
	return ranked
}

func costPerWearRows(items []Item) []CostPerWearRow {
	ranked := CostPerWear(items)
	rows := make([]CostPerWearRow, 0, len(ranked))
	for _, r := range ranked {
		needed := int((r.Item.Price.Minor + costPerWearTarget - 1) / costPerWearTarget)
		toGo := needed - r.Item.WearCount
		rows = append(rows, CostPerWearRow{ItemCostPerWear: r, WearsToTarget: max(toGo, 0), PaidOff: toGo <= 0})
	}
	return rows
}

func bestValue(items []Item) *ItemCostPerWear {
	ranked := CostPerWear(items)
	if len(ranked) == 0 {
		return nil
	}
	perCurrency := map[string]int{}
	for _, r := range ranked {
		perCurrency[r.Cost.Currency]++
	}
	currency := dominantCurrency(perCurrency)
	for i := len(ranked) - 1; i >= 0; i-- {
		if ranked[i].Cost.Currency == currency {
			return &ranked[i]
		}
	}
	return nil
}

func dominantCurrency(counts map[string]int) string {
	currency := ""
	for c, n := range counts {
		if currency == "" || n > counts[currency] || (n == counts[currency] && c < currency) {
			currency = c
		}
	}
	return currency
}

func dominantSpend(items []Item, spend []CurrencySpend) *CurrencySpend {
	counts := map[string]int{}
	for _, item := range items {
		if item.Price != nil && item.WearCount > 0 {
			counts[item.Price.Currency]++
		}
	}
	currency := dominantCurrency(counts)
	for i, s := range spend {
		if s.Total.Currency == currency {
			return &spend[i]
		}
	}
	return nil
}

func avgOutfit(wears []ItemWear) float64 {
	days := map[time.Time]bool{}
	for _, w := range wears {
		days[w.WornOn] = true
	}
	if len(days) == 0 {
		return 0
	}
	return float64(len(wears)) / float64(len(days))
}

func ghosts(items []Item, wears []ItemWear, lastWorn map[uuid.UUID]time.Time) []Ghost {
	worn := map[uuid.UUID]bool{}
	for _, w := range wears {
		worn[w.ItemID] = true
	}
	var out []Ghost
	for _, item := range items {
		if !worn[item.ID] {
			out = append(out, Ghost{Item: item, LastWorn: lastWorn[item.ID]})
		}
	}
	slices.SortStableFunc(out, func(a, b Ghost) int {
		return cmp.Or(cmp.Compare(boolRank(!a.LastWorn.IsZero()), boolRank(!b.LastWorn.IsZero())), a.LastWorn.Compare(b.LastWorn))
	})
	return out
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

func neglected(ghosts []Ghost) *Ghost {
	for i, g := range ghosts {
		if g.Item.Price != nil {
			return &ghosts[i]
		}
	}
	return nil
}

func facts(items []Item, wears []ItemWear, byID map[uuid.UUID]Item) Facts {
	var f Facts
	favItems := 0
	for _, item := range items {
		if item.Favourite {
			favItems++
		}
	}
	if favItems > 0 && len(wears) > 0 {
		favWears := 0
		for _, w := range wears {
			if byID[w.ItemID].Favourite {
				favWears++
			}
		}
		f.HasFavourites = true
		f.FavouriteItemsPct = favItems * percent / len(items)
		f.FavouriteWearsPct = favWears * percent / len(wears)
	}

	weekdayDays := map[time.Weekday]map[time.Time]bool{}
	colours := map[string]int{}
	byDay := map[time.Time][]uuid.UUID{}
	for _, w := range wears {
		if weekdayDays[w.WornOn.Weekday()] == nil {
			weekdayDays[w.WornOn.Weekday()] = map[time.Time]bool{}
		}
		weekdayDays[w.WornOn.Weekday()][w.WornOn] = true
		if c := byID[w.ItemID].Color; c != "" {
			colours[c]++
		}
		if !slices.Contains(byDay[w.WornOn], w.ItemID) {
			byDay[w.WornOn] = append(byDay[w.WornOn], w.ItemID)
		}
	}

	for wd := time.Sunday; wd <= time.Saturday; wd++ {
		if n := len(weekdayDays[wd]); n > 0 && (!f.HasWeekday || n > len(weekdayDays[f.BusiestWeekday])) {
			f.BusiestWeekday, f.HasWeekday = wd, true
		}
	}
	for c, n := range colours {
		if n > colours[f.TopColour] || (n == colours[f.TopColour] && c < f.TopColour) {
			f.TopColour = c
		}
	}

	type pair struct{ a, b uuid.UUID }
	pairs := map[pair]int{}
	for _, ids := range byDay {
		for i := range ids {
			for j := i + 1; j < len(ids); j++ {
				a, b := ids[i], ids[j]
				if a.String() > b.String() {
					a, b = b, a
				}
				pairs[pair{a, b}]++
			}
		}
	}
	var top pair
	for p, n := range pairs {
		if n > f.PairCount || (n == f.PairCount && p.a.String()+p.b.String() < top.a.String()+top.b.String()) {
			top, f.PairCount = p, n
		}
	}
	if f.PairCount >= minPairCoWears {
		a, b := byID[top.a], byID[top.b]
		f.PairA, f.PairB = &a, &b
	} else {
		f.PairCount = 0
	}
	return f
}

func rangeCategories(items []Item, wears []ItemWear, byID map[uuid.UUID]Item) []CategoryCount {
	counts := map[string]*CategoryCount{}
	get := func(category string) *CategoryCount {
		name := cmp.Or(category, "Other")
		c, ok := counts[name]
		if !ok {
			c = &CategoryCount{Category: name}
			counts[name] = c
		}
		return c
	}
	for _, item := range items {
		get(item.Category).Items++
	}
	for _, w := range wears {
		get(byID[w.ItemID].Category).Wears++
	}
	out := make([]CategoryCount, 0, len(counts))
	for _, c := range counts {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b CategoryCount) int { return cmp.Compare(a.Category, b.Category) })
	return out
}

type InsightsStore interface {
	ListItemWearsSince(ctx context.Context, from time.Time) ([]ItemWear, error)
	ListOutfitWearsSince(ctx context.Context, from time.Time) ([]OutfitWear, error)
	ListLastWornDates(ctx context.Context) (map[uuid.UUID]time.Time, error)
}

type InsightsOutfits interface {
	ListOutfits(ctx context.Context) ([]Outfit, error)
}

type NewInsightsServiceInput struct {
	Store   InsightsStore
	Items   ItemLister
	Outfits InsightsOutfits
	Now     func() time.Time
}

type InsightsService struct {
	store   InsightsStore
	items   ItemLister
	outfits InsightsOutfits
	now     func() time.Time
}

func NewInsightsService(in NewInsightsServiceInput) *InsightsService {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	return &InsightsService{store: in.Store, items: in.Items, outfits: in.Outfits, now: now}
}

func (s *InsightsService) Page(ctx context.Context, r InsightsRange) (Insights, error) {
	now := s.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	since := r.Since(today)

	items, err := s.items.ListItems(ctx)
	if err != nil {
		return Insights{}, fmt.Errorf("failed to list items: %w", err)
	}
	outfits, err := s.outfits.ListOutfits(ctx)
	if err != nil {
		return Insights{}, fmt.Errorf("failed to list outfits: %w", err)
	}
	itemWears, err := s.store.ListItemWearsSince(ctx, since)
	if err != nil {
		return Insights{}, fmt.Errorf("failed to list item wears: %w", err)
	}
	outfitWears, err := s.store.ListOutfitWearsSince(ctx, since)
	if err != nil {
		return Insights{}, fmt.Errorf("failed to list outfit wears: %w", err)
	}
	lastWorn, err := s.store.ListLastWornDates(ctx)
	if err != nil {
		return Insights{}, fmt.Errorf("failed to list last worn dates: %w", err)
	}

	return BuildInsights(BuildInsightsInput{
		Today: today, Range: r, Items: items, Outfits: outfits,
		ItemWears: itemWears, OutfitWears: outfitWears, LastWorn: lastWorn,
	}), nil
}
