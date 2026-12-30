package service

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
)

const (
	minUniformDays     = 3
	minRunnerUpDays    = 2
	minWeekdayPairDays = 2
	minRatedDays       = 3
	ratedDayThreshold  = 8
	monthsPerYear      = 12
)

type ReviewYearsInput struct {
	Today       time.Time
	ItemWears   []ItemWear
	OutfitWears []OutfitWear
}

func ReviewYears(in ReviewYearsInput) []int {
	first := in.Today.Year()
	note := func(t time.Time) {
		if !t.IsZero() {
			first = min(first, t.Year())
		}
	}
	for _, w := range in.ItemWears {
		note(w.WornOn)
	}
	for _, w := range in.OutfitWears {
		note(w.WornOn)
	}
	years := make([]int, 0, in.Today.Year()-first+1)
	for y := first; y <= in.Today.Year(); y++ {
		years = append(years, y)
	}
	return years
}

func ReviewSoFar(today time.Time, year int) bool {
	return year == today.Year() && (today.Month() != time.December || today.Day() != 31)
}

type BuildYearReviewInput struct {
	Today       time.Time
	Year        int
	Items       []Item
	Outfits     []Outfit
	ItemWears   []ItemWear
	OutfitWears []OutfitWear
	Trips       []TripSpan
	Pieces      []TripPieceFlag
	Weather     map[time.Time]RecordedWeather
	Units       Units
}

type YearReview struct {
	Year       int
	SoFar      bool
	Years      []int
	Days       *YearDays
	Uniform    *YearUniform
	Colour     *YearColour
	Money      *YearMoney
	Road       *YearRoad
	Weather    *YearWeather
	WeatherErr error
	Goodbyes   *YearGoodbyes
	Next       *YearNext
}

type YearDays struct {
	Logged    int
	Run       DayRun
	Weeks     [][]YearDay
	HasRated  bool
	HasTravel bool
}

type DayRun struct {
	Days     int
	From, To time.Time
}

type YearDayKind int

const (
	YearDayOutside YearDayKind = iota
	YearDayFuture
	YearDayNone
	YearDayLogged
	YearDayRated
	YearDayTravelling
)

type YearDay struct {
	Day  time.Time
	Kind YearDayKind
}

type YearUniform struct {
	Items        []Item
	Days         int
	Rating       *UniformRating
	RunnerUp     []Item
	RunnerUpDays int
	Monday       *ItemPair
	Saturday     *ItemPair
}

type UniformRating struct {
	Avg       float64
	Min, Days int
}

type ItemPair struct {
	A, B Item
	Days int
}

type YearColour struct {
	Top       SwatchShare
	Shares    []SwatchShare
	Months    []MonthColour
	Peak      *MonthShare
	Least     *SwatchShare
	LeastItem *Item
}

type SwatchShare struct {
	Swatch string
	Wears  int
	Pct    int
}

type MonthColour struct {
	Month  time.Month
	Shares []SwatchShare
}

type MonthShare struct {
	Month time.Month
	Pct   int
}

func BuildYearReview(in BuildYearReviewInput) YearReview {
	review, days := buildYearReview(in)
	review.Weather = yearWeather(yearWeatherInput{today: in.Today, days: days, weather: in.Weather, units: in.Units})
	return review
}

func buildYearReview(in BuildYearReviewInput) (YearReview, map[time.Time]bool) {
	out := YearReview{Year: in.Year, SoFar: ReviewSoFar(in.Today, in.Year)}
	from := time.Date(in.Year, time.January, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(1, 0, 0)
	wears := itemWearsBetween(in.ItemWears, from, to)
	outfitWears := outfitWearsBetween(in.OutfitWears, from, to)
	days := dressedDays(wears, outfitWears)
	if len(days) == 0 {
		return out, days
	}

	ratings := dayRatings(in.Outfits, outfitWears)
	out.Days = yearDays(yearDaysInput{today: in.Today, from: from, to: to, days: days, ratings: ratings, trips: in.Trips})
	worn := newWornItems(in.Items, wears)
	out.Uniform = yearUniform(worn, ratings)
	out.Colour = yearColour(worn)

	r := yearRange{from: from, to: to, end: to.AddDate(0, 0, -1)}
	if today := dateOnly(in.Today); today.Before(r.end) {
		r.end = today
	}
	ledger := newWearLedger(in.ItemWears)
	byID := make(map[uuid.UUID]Item, len(in.Items))
	for _, item := range in.Items {
		byID[item.ID] = item
	}
	out.Money = yearMoney(in.Items, ledger, r)
	road, tally := yearRoad(yearRoadInput{today: in.Today, items: byID, trips: in.Trips, pieces: in.Pieces, ledger: ledger})
	out.Road = road
	out.Goodbyes = yearGoodbyes(in.Items, r)
	out.Next = yearNext(yearNextInput{
		money: out.Money, uniform: out.Uniform, colour: rareColour(rareColourInput{items: in.Items, worn: worn, day: r.end, ledger: ledger}), items: byID, tally: tally,
	})
	return out, days
}

func dayRatings(outfits []Outfit, wears []OutfitWear) map[time.Time]int {
	rating := make(map[uuid.UUID]int, len(outfits))
	for _, o := range outfits {
		if o.ManualRating != nil {
			rating[o.ID] = *o.ManualRating
		}
	}
	out := map[time.Time]int{}
	for _, w := range wears {
		r, ok := rating[w.OutfitID]
		if !ok {
			continue
		}
		if prev, seen := out[w.WornOn]; !seen || r > prev {
			out[w.WornOn] = r
		}
	}
	return out
}

func longestRun(days map[time.Time]bool) DayRun {
	sorted := make([]time.Time, 0, len(days))
	for d := range days {
		sorted = append(sorted, d)
	}
	slices.SortFunc(sorted, func(a, b time.Time) int { return a.Compare(b) })
	var best, run DayRun
	for i, d := range sorted {
		if i > 0 && sorted[i-1].AddDate(0, 0, 1).Equal(d) {
			run.Days++
			run.To = d
		} else {
			run = DayRun{Days: 1, From: d, To: d}
		}
		if run.Days >= best.Days {
			best = run
		}
	}
	return best
}

type yearDaysInput struct {
	today, from, to time.Time
	days            map[time.Time]bool
	ratings         map[time.Time]int
	trips           []TripSpan
}

func yearDays(in yearDaysInput) *YearDays {
	out := &YearDays{Logged: len(in.days), Run: longestRun(in.days)}
	start := in.from.AddDate(0, 0, -((int(in.from.Weekday()) + daysPerWeek - 1) % daysPerWeek))
	for weekStart := start; weekStart.Before(in.to); weekStart = weekStart.AddDate(0, 0, daysPerWeek) {
		week := make([]YearDay, daysPerWeek)
		for i := range week {
			day := weekStart.AddDate(0, 0, i)
			kind := yearDayKind(in, day)
			out.HasRated = out.HasRated || kind == YearDayRated
			out.HasTravel = out.HasTravel || kind == YearDayTravelling
			week[i] = YearDay{Day: day, Kind: kind}
		}
		out.Weeks = append(out.Weeks, week)
	}
	return out
}

func yearDayKind(in yearDaysInput, day time.Time) YearDayKind {
	switch {
	case day.Before(in.from) || !day.Before(in.to):
		return YearDayOutside
	case day.After(in.today):
		return YearDayFuture
	case travelling(in.trips, day):
		return YearDayTravelling
	case in.ratings[day] >= ratedDayThreshold:
		return YearDayRated
	case in.days[day]:
		return YearDayLogged
	default:
		return YearDayNone
	}
}

func travelling(trips []TripSpan, day time.Time) bool {
	for _, t := range trips {
		if !day.Before(t.Depart) && !day.After(t.Return) {
			return true
		}
	}
	return false
}

type wornItems struct {
	items map[string]Item
	byDay map[time.Time][]string
	wears []keyedWear
}

type keyedWear struct {
	key    string
	wornOn time.Time
}

func itemKey(item Item) string {
	if item.GroupID != nil {
		return item.GroupID.String()
	}
	return item.ID.String()
}

func newWornItems(items []Item, wears []ItemWear) wornItems {
	byID := make(map[uuid.UUID]Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	out := wornItems{items: map[string]Item{}, byDay: map[time.Time][]string{}}
	for _, w := range wears {
		item, ok := byID[w.ItemID]
		if !ok {
			continue
		}
		key := itemKey(item)
		if prev, seen := out.items[key]; !seen || (prev.Archived && !item.Archived) {
			out.items[key] = item
		}
		out.wears = append(out.wears, keyedWear{key: key, wornOn: w.WornOn})
		if !slices.Contains(out.byDay[w.WornOn], key) {
			out.byDay[w.WornOn] = append(out.byDay[w.WornOn], key)
		}
	}
	for day := range out.byDay {
		slices.Sort(out.byDay[day])
	}
	return out
}

func (w wornItems) pick(keys []string) []Item {
	out := make([]Item, len(keys))
	for i, k := range keys {
		out[i] = w.items[k]
	}
	slices.SortStableFunc(out, func(a, b Item) int { return cmp.Compare(categoryRank(a.Category), categoryRank(b.Category)) })
	return out
}

type comboCount struct {
	keys []string
	days []time.Time
	last time.Time
}

type countCombosInput struct {
	byDay map[time.Time][]string
	size  int
	keep  func(time.Time) bool
}

func countCombos(in countCombosInput) []comboCount {
	counts := map[string]*comboCount{}
	for day, keys := range in.byDay {
		if !in.keep(day) {
			continue
		}
		for _, combo := range combinations(keys, in.size) {
			id := strings.Join(combo, "|")
			c, ok := counts[id]
			if !ok {
				c = &comboCount{keys: combo}
				counts[id] = c
			}
			c.days = append(c.days, day)
			if day.After(c.last) {
				c.last = day
			}
		}
	}
	out := make([]comboCount, 0, len(counts))
	for _, c := range counts {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b comboCount) int {
		return cmp.Or(
			cmp.Compare(len(b.days), len(a.days)),
			b.last.Compare(a.last),
			cmp.Compare(strings.Join(a.keys, "|"), strings.Join(b.keys, "|")),
		)
	})
	return out
}

func combinations(keys []string, size int) [][]string {
	if size == 0 {
		return [][]string{{}}
	}
	var out [][]string
	for i := 0; i+size <= len(keys); i++ {
		for _, rest := range combinations(keys[i+1:], size-1) {
			out = append(out, append([]string{keys[i]}, rest...))
		}
	}
	return out
}

func overlap(a, b []string) int {
	n := 0
	for _, k := range a {
		if slices.Contains(b, k) {
			n++
		}
	}
	return n
}

func yearUniform(worn wornItems, ratings map[time.Time]int) *YearUniform {
	triples := countCombos(countCombosInput{byDay: worn.byDay, size: 3, keep: func(time.Time) bool { return true }})
	if len(triples) == 0 || len(triples[0].days) < minUniformDays {
		return nil
	}
	top := triples[0]
	out := &YearUniform{Items: worn.pick(top.keys), Days: len(top.days), Rating: uniformRating(top.days, ratings)}
	for _, t := range triples[1:] {
		if len(t.days) < minRunnerUpDays {
			break
		}
		if overlap(t.keys, top.keys) <= 1 {
			out.RunnerUp, out.RunnerUpDays = worn.pick(t.keys), len(t.days)
			break
		}
	}
	out.Monday = weekdayPair(worn, time.Monday)
	out.Saturday = weekdayPair(worn, time.Saturday)
	return out
}

func weekdayPair(worn wornItems, wd time.Weekday) *ItemPair {
	pairs := countCombos(countCombosInput{byDay: worn.byDay, size: 2, keep: func(d time.Time) bool { return d.Weekday() == wd }})
	if len(pairs) == 0 || len(pairs[0].days) < minWeekdayPairDays {
		return nil
	}
	items := worn.pick(pairs[0].keys)
	return &ItemPair{A: items[0], B: items[1], Days: len(pairs[0].days)}
}

func uniformRating(days []time.Time, ratings map[time.Time]int) *UniformRating {
	out := UniformRating{Min: math.MaxInt}
	total := 0
	for _, d := range days {
		r, ok := ratings[d]
		if !ok {
			continue
		}
		out.Days++
		total += r
		out.Min = min(out.Min, r)
	}
	if out.Days < minRatedDays {
		return nil
	}
	out.Avg = float64(total) / float64(out.Days)
	return &out
}

func yearColour(worn wornItems) *YearColour {
	total := map[string]int{}
	monthly := make([]map[string]int, monthsPerYear)
	carriers := map[string]map[string]bool{}
	sum := 0
	for _, w := range worn.wears {
		swatch := itemSwatch(worn.items[w.key])
		if swatch == "" {
			continue
		}
		sum++
		total[swatch]++
		m := w.wornOn.Month() - 1
		if monthly[m] == nil {
			monthly[m] = map[string]int{}
		}
		monthly[m][swatch]++
		if carriers[swatch] == nil {
			carriers[swatch] = map[string]bool{}
		}
		carriers[swatch][w.key] = true
	}
	if sum == 0 {
		return nil
	}

	out := &YearColour{Shares: swatchShares(total, sum)}
	out.Top = out.Shares[0]
	var order []string
	for _, s := range out.Shares {
		order = append(order, s.Swatch)
	}
	months := 0
	for i, counts := range monthly {
		mc := MonthColour{Month: time.Month(i + 1)}
		n := 0
		for _, c := range counts {
			n += c
		}
		for _, swatch := range order {
			if c := counts[swatch]; c > 0 {
				mc.Shares = append(mc.Shares, SwatchShare{Swatch: swatch, Wears: c, Pct: pct(c, n)})
			}
		}
		if n > 0 {
			months++
			if p := pct(counts[out.Top.Swatch], n); p > 0 && (out.Peak == nil || p > out.Peak.Pct) {
				out.Peak = &MonthShare{Month: mc.Month, Pct: p}
			}
		}
		out.Months = append(out.Months, mc)
	}
	if months < 2 {
		out.Peak = nil
	}
	if len(out.Shares) >= 2 {
		least := out.Shares[len(out.Shares)-1]
		out.Least = &least
		if keys := carriers[least.Swatch]; len(keys) == 1 {
			for k := range keys {
				item := worn.items[k]
				out.LeastItem = &item
			}
		}
	}
	return out
}

func swatchShares(counts map[string]int, sum int) []SwatchShare {
	out := make([]SwatchShare, 0, len(counts))
	for swatch, n := range counts {
		out = append(out, SwatchShare{Swatch: swatch, Wears: n, Pct: pct(n, sum)})
	}
	slices.SortFunc(out, func(a, b SwatchShare) int {
		return cmp.Or(cmp.Compare(b.Wears, a.Wears), cmp.Compare(a.Swatch, b.Swatch))
	})
	return out
}

func pct(n, total int) int {
	if total == 0 {
		return 0
	}
	return int(math.Round(float64(n*percent) / float64(total)))
}

func (s *InsightsService) Year(ctx context.Context, year int) (YearReview, error) {
	today := clock.TodayAt(s.now(), clock.Location(ctx))
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return YearReview{}, fmt.Errorf("failed to list items: %w", err)
	}
	archived, err := s.archived.ListArchivedItems(ctx)
	if err != nil {
		return YearReview{}, fmt.Errorf("failed to list archived items: %w", err)
	}
	if s.costs != nil {
		if items, err = s.costs.AttachRepairCosts(ctx, items); err != nil {
			return YearReview{}, fmt.Errorf("failed to attach repair costs: %w", err)
		}
		if archived, err = s.costs.AttachRepairCosts(ctx, archived); err != nil {
			return YearReview{}, fmt.Errorf("failed to attach archived repair costs: %w", err)
		}
	}
	outfits, err := s.outfits.ListAllOutfits(ctx)
	if err != nil {
		return YearReview{}, fmt.Errorf("failed to list outfits: %w", err)
	}
	itemWears, err := s.store.ListItemWearsSince(ctx, time.Time{})
	if err != nil {
		return YearReview{}, fmt.Errorf("failed to list item wears: %w", err)
	}
	outfitWears, err := s.store.ListOutfitWearsSince(ctx, time.Time{})
	if err != nil {
		return YearReview{}, fmt.Errorf("failed to list outfit wears: %w", err)
	}

	all := slices.Concat(items, archived)
	years := ReviewYears(ReviewYearsInput{Today: today, ItemWears: itemWears, OutfitWears: outfitWears})
	if !slices.Contains(years, year) {
		return YearReview{}, fmt.Errorf("failed to find review year %d: %w", year, ErrNotFound)
	}

	var trips []TripSpan
	var pieces []TripPieceFlag
	if s.trips != nil {
		owner := identity.GetFromContext(ctx).UserID
		from := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
		trips, err = s.trips.Spans(ctx, owner, from, from.AddDate(1, 0, -1))
		if err != nil {
			return YearReview{}, fmt.Errorf("failed to list trips: %w", err)
		}
		if len(trips) > 0 {
			ids := make([]uuid.UUID, len(trips))
			for i, t := range trips {
				ids[i] = t.ID
			}
			if pieces, err = s.trips.PieceFlags(ctx, owner, ids); err != nil {
				return YearReview{}, fmt.Errorf("failed to list trip pieces: %w", err)
			}
		}
	}

	review, days := buildYearReview(BuildYearReviewInput{
		Today: today, Year: year, Items: all, Outfits: outfits, ItemWears: itemWears, OutfitWears: outfitWears, Trips: trips, Pieces: pieces,
	})
	review.Years = years
	review.Weather, review.WeatherErr = s.loadYearWeather(ctx, loadYearWeatherInput{year: year, today: today, days: days})
	return review, nil
}

type ReviewLink struct {
	Year      int
	Highlight bool
	SoFar     bool
}

func reviewLink(today time.Time, wears []ItemWear, outfitWears []OutfitWear) ReviewLink {
	link := ReviewLink{Year: today.Year(), Highlight: today.Month() == time.December || today.Month() == time.January}
	if today.Month() == time.January {
		from := time.Date(today.Year()-1, time.January, 1, 0, 0, 0, 0, time.UTC)
		to := from.AddDate(1, 0, 0)
		if len(itemWearsBetween(wears, from, to)) > 0 || len(outfitWearsBetween(outfitWears, from, to)) > 0 {
			link.Year--
		}
	}
	link.SoFar = ReviewSoFar(today, link.Year)
	return link
}
