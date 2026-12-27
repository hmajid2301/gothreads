package service

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service/colours"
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
	daysPerWeek       = 7
	maxWeeks          = 52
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

func (r InsightsRange) Days() int {
	switch r {
	case InsightsRange30d:
		return 30
	case InsightsRangeYear:
		return 365
	case InsightsRangeAll:
		return 0
	default:
		return 90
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
	Today         time.Time
	Range         InsightsRange
	Items         []Item
	Outfits       []Outfit
	ItemWears     []ItemWear
	OutfitWears   []OutfitWear
	LastWorn      map[uuid.UUID]time.Time
	ArchivedItems []Item
	Repairs       []Repair
	Location      *time.Location
}

type Insights struct {
	Range            InsightsRange
	Since            time.Time
	RangeDays        int
	Previous         *PeriodSummary
	Weekly           []int
	MostOverdue      *Item
	NeverWorn        int
	SeasonFavourites []SeasonFavourites
	YearRoundCore    []Item
	AvgOutfit        float64
	Spend            *CurrencySpend
	Money            *CurrencyMoney
	DaysDressed      int
	Wears            int
	ItemsWorn        int
	TotalItems       int
	ClosetInUse      int
	Streak           int
	BestStreak       int
	Stats            WardrobeStats
	DueCount         int
	MostWornItems    []ItemCount
	MostWornOutfits  []OutfitCount
	BestValue        *ItemCostPerWear
	Neglected        *Ghost
	CostPerWear      []CostPerWearRow
	Ghosts           []Ghost
	Facts            Facts
	Categories       []CategoryCount
	Swatches         []SwatchCount
	Leaving          *LeavingSummary
	Repairs          *RepairsSummary
	Weekdays         [daysPerWeek]int
	OutfitRepeat     OutfitRepeat
	InOut            InOut
	Brands           Brands
	Materials        []MaterialShare
}

type PeriodSummary struct {
	DaysDressed int
	ClosetInUse int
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
	Item       Item
	LastWorn   time.Time
	DaysUnworn int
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
	TopBrand          string
	TopMaterial       string
	PairA             *Item
	PairB             *Item
	PairCount         int
}

func BuildInsights(in BuildInsightsInput) Insights {
	items := slices.DeleteFunc(activeItems(in.Items), func(item Item) bool { return item.IsDraft })
	byID := make(map[uuid.UUID]Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	since := in.Range.Since(in.Today)
	var activeWears []ItemWear
	for _, w := range in.ItemWears {
		if _, ok := byID[w.ItemID]; ok {
			activeWears = append(activeWears, w)
		}
	}
	wears := itemWearsBetween(activeWears, since, time.Time{})
	outfitWears := outfitWearsBetween(in.OutfitWears, since, time.Time{})

	out := Insights{
		Range:      in.Range,
		Since:      since,
		RangeDays:  in.Range.Days(),
		Wears:      len(wears),
		TotalItems: len(items),
		Stats:      SummarizeWardrobe(SummarizeWardrobeInput{Active: items, Archived: in.ArchivedItems}),
		DueCount:   len(DueForWash(items, in.Today)),
	}

	days := dressedDays(wears, outfitWears)
	out.DaysDressed = len(days)
	out.Previous = previousPeriod(in.Range, since, activeWears, in.OutfitWears, len(items))
	out.Weekly = weekly(in.Range, in.Today, since, activeWears, in.OutfitWears)
	if due := DueForWash(items, in.Today); len(due) > 0 {
		out.MostOverdue = &due[0]
	}
	out.AvgOutfit = avgOutfit(wears)
	out.Spend, out.Money = dominantSpend(items, out.Stats)
	out.Streak, out.BestStreak = streaks(dressedDays(activeWears, in.OutfitWears), in.Today)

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
	out.Ghosts = ghosts(ghostsInput{Items: items, Wears: wears, LastWorn: in.LastWorn, Today: in.Today})
	out.Neglected = neglected(out.Ghosts)
	for _, g := range out.Ghosts {
		if g.LastWorn.IsZero() {
			out.NeverWorn++
		}
	}
	out.SeasonFavourites, out.YearRoundCore = seasonFavourites(in.Today, activeWears, in.OutfitWears, byID, in.Outfits)
	out.Weekdays = weekdays(days)
	out.OutfitRepeat = outfitRepeat(outfitWears, out.DaysDressed)
	out.Brands = brands(brandsInput{Items: items, Wears: wears, ByID: byID})
	out.Materials = materialMix(wears, byID)
	out.Facts = facts(items, wears, byID)
	out.Facts.BusiestWeekday, out.Facts.HasWeekday = busiestWeekday(out.Weekdays)
	if len(out.Brands.ByWears) > 0 {
		out.Facts.TopBrand = out.Brands.ByWears[0].Brand
	}
	if len(out.Materials) > 0 && out.Materials[0].Name != "Other" {
		out.Facts.TopMaterial = out.Materials[0].Name
	}
	out.InOut = inOut(inOutInput{
		Items: items, Archived: in.ArchivedItems, Window: window{Since: since, Today: in.Today}, Location: cmp.Or(in.Location, time.UTC),
	})
	out.Categories = rangeCategories(items, wears, byID)
	out.Swatches = rangeSwatches(items)
	out.Leaving = Leaving(in.ArchivedItems, since)
	out.Repairs = RepairsInsight(in.Repairs, since)
	return out
}

func itemWearsBetween(wears []ItemWear, from, to time.Time) []ItemWear {
	var out []ItemWear
	for _, w := range wears {
		if !w.WornOn.Before(from) && (to.IsZero() || w.WornOn.Before(to)) {
			out = append(out, w)
		}
	}
	return out
}

func outfitWearsBetween(wears []OutfitWear, from, to time.Time) []OutfitWear {
	var out []OutfitWear
	for _, w := range wears {
		if !w.WornOn.Before(from) && (to.IsZero() || w.WornOn.Before(to)) {
			out = append(out, w)
		}
	}
	return out
}

func dressedDays(wears []ItemWear, outfitWears []OutfitWear) map[time.Time]bool {
	days := map[time.Time]bool{}
	for _, w := range wears {
		days[w.WornOn] = true
	}
	for _, w := range outfitWears {
		days[w.WornOn] = true
	}
	return days
}

func previousPeriod(r InsightsRange, since time.Time, wears []ItemWear, outfitWears []OutfitWear, totalItems int) *PeriodSummary {
	if r.Days() == 0 {
		return nil
	}
	from := since.AddDate(0, 0, -r.Days())
	prevWears := itemWearsBetween(wears, from, since)
	days := dressedDays(prevWears, outfitWearsBetween(outfitWears, from, since))
	if len(days) == 0 {
		return nil
	}
	worn := map[uuid.UUID]bool{}
	for _, w := range prevWears {
		worn[w.ItemID] = true
	}
	summary := &PeriodSummary{DaysDressed: len(days)}
	if totalItems > 0 {
		summary.ClosetInUse = len(worn) * percent / totalItems
	}
	return summary
}

func weekly(r InsightsRange, today, since time.Time, wears []ItemWear, outfitWears []OutfitWear) []int {
	weeks := maxWeeks
	if d := r.Days(); d > 0 {
		weeks = min((d+daysPerWeek-1)/daysPerWeek, maxWeeks)
	}
	days := dressedDays(wears, outfitWears)
	out := make([]int, weeks)
	for i := range out {
		end := today.AddDate(0, 0, -daysPerWeek*(weeks-1-i))
		for d := range daysPerWeek {
			if day := end.AddDate(0, 0, -d); !day.Before(since) && days[day] {
				out[i]++
			}
		}
	}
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
	return current, longestRun(days).Days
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
		paidOff := r.Net.PaidOff(r.Item.WearCount)
		toGo := 0
		if !paidOff {
			needed := int((max(r.Net.Net.Minor, 0) + costPerWearTarget - 1) / costPerWearTarget)
			toGo = max(needed-r.Item.WearCount, 0)
		}
		rows = append(rows, CostPerWearRow{ItemCostPerWear: r, WearsToTarget: toGo, PaidOff: paidOff})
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

func dominantSpend(items []Item, stats WardrobeStats) (*CurrencySpend, *CurrencyMoney) {
	counts := map[string]int{}
	for _, item := range items {
		if item.Price != nil && item.WearCount > 0 {
			counts[item.Price.Currency]++
		}
	}
	currency := dominantCurrency(counts)
	var spend *CurrencySpend
	for i, s := range stats.Spend {
		if s.Total.Currency == currency {
			spend = &stats.Spend[i]
		}
	}
	if spend == nil {
		return nil, nil
	}
	for i, m := range stats.Money {
		if m.Currency == currency {
			return spend, &stats.Money[i]
		}
	}
	return spend, nil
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

type ghostsInput struct {
	Items    []Item
	Wears    []ItemWear
	LastWorn map[uuid.UUID]time.Time
	Today    time.Time
}

func ghosts(in ghostsInput) []Ghost {
	worn := map[uuid.UUID]bool{}
	for _, w := range in.Wears {
		worn[w.ItemID] = true
	}
	var out []Ghost
	for _, item := range in.Items {
		if !worn[item.ID] {
			g := Ghost{Item: item, LastWorn: in.LastWorn[item.ID]}
			if !g.LastWorn.IsZero() {
				g.DaysUnworn = daysBetween(g.LastWorn, in.Today)
			}
			out = append(out, g)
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

	colours := map[string]int{}
	byDay := map[time.Time][]uuid.UUID{}
	for _, w := range wears {
		if c := byID[w.ItemID].Color; c != "" {
			colours[c]++
		}
		if !slices.Contains(byDay[w.WornOn], w.ItemID) {
			byDay[w.WornOn] = append(byDay[w.WornOn], w.ItemID)
		}
	}

	for c, n := range colours {
		if n > colours[f.TopColour] || (n == colours[f.TopColour] && c < f.TopColour) {
			f.TopColour = c
		}
	}
	f.TopColour = titleCase(f.TopColour)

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

func titleCase(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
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
	worn := map[uuid.UUID]bool{}
	for _, w := range wears {
		c := get(byID[w.ItemID].Category)
		c.Wears++
		if !worn[w.ItemID] {
			worn[w.ItemID] = true
			c.ItemsWorn++
		}
	}
	out := make([]CategoryCount, 0, len(counts))
	for _, c := range counts {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b CategoryCount) int {
		return cmp.Or(cmp.Compare(a.ItemsWorn*b.Items, b.ItemsWorn*a.Items), cmp.Compare(a.Category, b.Category))
	})
	return out
}

func rangeSwatches(items []Item) []SwatchCount {
	counts := map[string]int{}
	for _, item := range items {
		swatch := item.ColorSwatch
		if swatch == "" {
			swatch = colours.Match(item.Color)
		}
		if swatch == "" {
			continue
		}
		counts[swatch]++
	}
	out := make([]SwatchCount, 0, len(counts))
	for swatch, n := range counts {
		out = append(out, SwatchCount{Swatch: swatch, Items: n})
	}
	slices.SortFunc(out, func(a, b SwatchCount) int {
		return cmp.Or(cmp.Compare(b.Items, a.Items), cmp.Compare(a.Swatch, b.Swatch))
	})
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

type InsightsArchived interface {
	ListArchivedItems(ctx context.Context) ([]Item, error)
}

type InsightsRepairs interface {
	ListRepairs(ctx context.Context, filter RepairFilter) ([]Repair, error)
}

type InsightsTrips interface {
	Spans(ctx context.Context, owner uuid.UUID, from, to time.Time) ([]TripSpan, error)
	PieceFlags(ctx context.Context, owner uuid.UUID, tripIDs []uuid.UUID) ([]TripPieceFlag, error)
}

type InsightsCalendar interface {
	ListOutfitDays(ctx context.Context, from, to time.Time) ([]OutfitDay, error)
}

type InsightsWeather interface {
	Forecast(ctx context.Context) (map[string]Weather, error)
}

type InsightsHistory interface {
	ByRange(ctx context.Context, in WeatherRangeInput) (map[time.Time]RecordedWeather, error)
	ByDays(ctx context.Context, in WeatherDaysInput) (map[time.Time]RecordedWeather, error)
}

type InsightsSettings interface {
	GetSettings(ctx context.Context) (Settings, error)
}

type InsightsStates interface {
	Suppressed(ctx context.Context, today time.Time) (map[string]bool, error)
	ClearedSince(ctx context.Context, from time.Time) ([]InsightState, error)
}

type NewInsightsServiceInput struct {
	Store    InsightsStore
	Items    ItemLister
	Archived InsightsArchived
	Outfits  InsightsOutfits
	Repairs  InsightsRepairs
	Costs    RepairCostAttacher
	Trips    InsightsTrips
	Calendar InsightsCalendar
	States   InsightsStates
	Weather  InsightsWeather
	History  InsightsHistory
	Settings InsightsSettings
	Logger   *slog.Logger
	Now      func() time.Time
}

type InsightsService struct {
	store    InsightsStore
	items    ItemLister
	archived InsightsArchived
	outfits  InsightsOutfits
	repairs  InsightsRepairs
	costs    RepairCostAttacher
	trips    InsightsTrips
	calendar InsightsCalendar
	states   InsightsStates
	weather  InsightsWeather
	history  InsightsHistory
	settings InsightsSettings
	logger   *slog.Logger
	now      func() time.Time
}

func NewInsightsService(in NewInsightsServiceInput) *InsightsService {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	logger := in.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &InsightsService{
		store: in.Store, items: in.Items, archived: in.Archived, outfits: in.Outfits, repairs: in.Repairs, costs: in.Costs,
		trips: in.Trips, calendar: in.Calendar, states: in.States, weather: in.Weather, history: in.History, settings: in.Settings, logger: logger, now: now,
	}
}

type InsightsOverview struct {
	Insights Insights
	Inbox    InboxView
	InboxErr error
}

func (s *InsightsService) Page(ctx context.Context, r InsightsRange) (Insights, error) {
	data, err := s.loadWardrobe(ctx)
	if err != nil {
		return Insights{}, err
	}
	return s.buildPage(ctx, data, r)
}

func (s *InsightsService) Overview(ctx context.Context, r InsightsRange) (InsightsOverview, error) {
	data, err := s.loadWardrobe(ctx)
	if err != nil {
		return InsightsOverview{}, err
	}
	insights, err := s.buildPage(ctx, data, r)
	if err != nil {
		return InsightsOverview{}, err
	}
	out := InsightsOverview{Insights: insights}
	if out.Inbox, out.InboxErr = s.inbox(ctx, data); out.InboxErr != nil {
		out.Inbox = inboxWithoutCards(data)
	}
	return out, nil
}

type wardrobeData struct {
	Today       time.Time
	Location    *time.Location
	Items       []Item
	Archived    []Item
	ItemWears   []ItemWear
	OutfitWears []OutfitWear
	Repairs     []Repair
}

func (s *InsightsService) loadWardrobe(ctx context.Context) (wardrobeData, error) {
	loc := clock.Location(ctx)
	data := wardrobeData{Today: clock.TodayAt(s.now(), loc), Location: loc}
	var err error
	if data.Items, err = s.items.ListItems(ctx); err != nil {
		return data, fmt.Errorf("failed to list items: %w", err)
	}
	if s.archived != nil {
		if data.Archived, err = s.archived.ListArchivedItems(ctx); err != nil {
			return data, fmt.Errorf("failed to list archived items: %w", err)
		}
	}
	if s.costs != nil {
		if data.Items, err = s.costs.AttachRepairCosts(ctx, data.Items); err != nil {
			return data, fmt.Errorf("failed to attach repair costs: %w", err)
		}
	}
	if s.costs != nil && len(data.Archived) > 0 {
		if data.Archived, err = s.costs.AttachRepairCosts(ctx, data.Archived); err != nil {
			return data, fmt.Errorf("failed to attach archived repair costs: %w", err)
		}
	}
	if data.ItemWears, err = s.store.ListItemWearsSince(ctx, time.Time{}); err != nil {
		return data, fmt.Errorf("failed to list item wears: %w", err)
	}
	if data.OutfitWears, err = s.store.ListOutfitWearsSince(ctx, time.Time{}); err != nil {
		return data, fmt.Errorf("failed to list outfit wears: %w", err)
	}
	if s.repairs != nil {
		if data.Repairs, err = s.repairs.ListRepairs(ctx, RepairFilter{IncludeArchived: true}); err != nil {
			return data, fmt.Errorf("failed to list repairs: %w", err)
		}
	}
	return data, nil
}

func (s *InsightsService) buildPage(ctx context.Context, data wardrobeData, r InsightsRange) (Insights, error) {
	outfits, err := s.outfits.ListOutfits(ctx)
	if err != nil {
		return Insights{}, fmt.Errorf("failed to list outfits: %w", err)
	}
	lastWorn, err := s.store.ListLastWornDates(ctx)
	if err != nil {
		return Insights{}, fmt.Errorf("failed to list last worn dates: %w", err)
	}
	return BuildInsights(BuildInsightsInput{
		Today: data.Today, Range: r, Items: data.Items, Outfits: outfits,
		ItemWears: data.ItemWears, OutfitWears: data.OutfitWears, LastWorn: lastWorn, ArchivedItems: data.Archived, Repairs: data.Repairs,
		Location: data.Location,
	}), nil
}
