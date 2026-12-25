package service

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	minHardestWears   = 10
	yearMoneyTop      = 3
	minStowawayTrips  = 2
	maxRareColourPct  = 10
	archiveWhyWornOut = "worn_out"
)

var perWearTargets = []int64{5000, 2000, 1000, 500}

type YearMoney struct {
	PerWear        Money
	Previous       *Money
	Spent, GotBack Money
	Hardest        []ItemPerWear
	Paying         []ItemPerWear
}

type ItemPerWear struct {
	Item    Item
	Wears   int
	Cost    Money
	PerWear Money
}

type YearRoad struct {
	Trips     []YearTrip
	CameAlong int
	NeverWorn int
	Stowaway  *Stowaway
}

type YearTrip struct {
	Span            TripSpan
	CameAlong, Worn int
}

type Stowaway struct {
	Item  Item
	Trips int
}

type YearGoodbyes struct {
	Count, WornOut int
	Items          []Item
}

type YearNext struct {
	CostPerWear *CostPerWearResolution
	Colour      *ColourResolution
	Packing     *PackingResolution
	Uniform     []Item
}

type CostPerWearResolution struct {
	Item   Item
	Wears  int
	Target Money
}

type ColourResolution struct {
	Swatch string
	Days   int
	Pct    int
}

type PackingResolution struct {
	Item  Item
	Trips int
}

type yearRange struct {
	from, to, end time.Time
}

type wearLedger map[uuid.UUID][]time.Time

func newWearLedger(wears []ItemWear) wearLedger {
	out := wearLedger{}
	for _, w := range wears {
		out[w.ItemID] = append(out[w.ItemID], w.WornOn)
	}
	return out
}

func (l wearLedger) countBy(id uuid.UUID, day time.Time) int {
	n := 0
	for _, d := range l[id] {
		if !d.After(day) {
			n++
		}
	}
	return n
}

func (l wearLedger) wornBetween(id uuid.UUID, from, to time.Time) bool {
	return slices.ContainsFunc(l[id], func(d time.Time) bool { return !d.Before(from) && !d.After(to) })
}

func (l wearLedger) owns(item Item, day time.Time) bool {
	if item.Archived && (item.Archive.LeftOn == nil || !item.Archive.LeftOn.After(day)) {
		return false
	}
	acquired := dateOnly(item.CreatedAt)
	if item.AcquiredOn != nil {
		acquired = dateOnly(*item.AcquiredOn)
	}
	return !acquired.After(day) || l.countBy(item.ID, day) > 0
}

func ownedCost(item Item) (Money, bool) {
	net, ok := ItemNetCost(item)
	if !ok {
		return Money{}, false
	}
	return Money{Minor: net.Price.Minor + net.Repairs.Minor, Currency: net.Price.Currency}, true
}

func (l wearLedger) mainCurrency(items []Item, day time.Time) string {
	counts := map[string]int{}
	for _, item := range items {
		if item.Price != nil && l.owns(item, day) {
			counts[item.Price.Currency]++
		}
	}
	best := ""
	for _, currency := range slices.Sorted(maps.Keys(counts)) {
		if best == "" || counts[currency] > counts[best] {
			best = currency
		}
	}
	return best
}

type perWearInput struct {
	items    []Item
	ledger   wearLedger
	day      time.Time
	currency string
}

func perWearRows(in perWearInput) []ItemPerWear {
	var out []ItemPerWear
	for _, item := range in.items {
		if item.Price == nil || item.Price.Currency != in.currency || !in.ledger.owns(item, in.day) {
			continue
		}
		cost, _ := ownedCost(item)
		wears := in.ledger.countBy(item.ID, in.day)
		out = append(out, ItemPerWear{Item: item, Wears: wears, Cost: cost, PerWear: cost.PerWear(wears)})
	}
	return out
}

func averagePerWear(rows []ItemPerWear, currency string) (Money, bool) {
	total := Money{Currency: currency}
	wears := 0
	for _, r := range rows {
		total.Minor += r.Cost.Minor
		wears += r.Wears
	}
	if wears == 0 {
		return Money{}, false
	}
	return total.PerWear(wears), true
}

func yearMoney(items []Item, ledger wearLedger, r yearRange) *YearMoney {
	currency := ledger.mainCurrency(items, r.end)
	if currency == "" {
		return nil
	}
	rows := perWearRows(perWearInput{items: items, ledger: ledger, day: r.end, currency: currency})
	avg, ok := averagePerWear(rows, currency)
	if !ok {
		return nil
	}
	out := &YearMoney{PerWear: avg, Spent: Money{Currency: currency}, GotBack: Money{Currency: currency}}
	before := r.from.AddDate(0, 0, -1)
	if prev, ok := averagePerWear(perWearRows(perWearInput{items: items, ledger: ledger, day: before, currency: currency}), currency); ok {
		out.Previous = &prev
	}
	inYear := func(t *time.Time) bool { return t != nil && !t.Before(r.from) && t.Before(r.to) }
	for _, item := range items {
		if item.Price != nil && item.Price.Currency == currency && inYear(item.AcquiredOn) {
			out.Spent.Minor += item.Price.Minor
		}
		if a := item.Archive.Amount; item.Archived && a != nil && a.Currency == currency && inYear(item.Archive.LeftOn) {
			out.GotBack.Minor += a.Minor
		}
	}

	byName := func(a, b ItemPerWear) int { return cmp.Compare(a.Item.Name, b.Item.Name) }
	var hardest, paying []ItemPerWear
	for _, row := range rows {
		if row.Wears >= minHardestWears {
			hardest = append(hardest, row)
		}
	}
	slices.SortFunc(hardest, func(a, b ItemPerWear) int { return cmp.Or(cmp.Compare(a.PerWear.Minor, b.PerWear.Minor), byName(a, b)) })
	out.Hardest = hardest[:min(len(hardest), yearMoneyTop)]
	for _, row := range rows {
		if row.Wears > 0 && !slices.ContainsFunc(out.Hardest, func(h ItemPerWear) bool { return h.Item.ID == row.Item.ID }) {
			paying = append(paying, row)
		}
	}
	slices.SortFunc(paying, func(a, b ItemPerWear) int { return cmp.Or(cmp.Compare(b.PerWear.Minor, a.PerWear.Minor), byName(a, b)) })
	out.Paying = paying[:min(len(paying), yearMoneyTop)]
	return out
}

type tripItemTally struct {
	along, unworn int
}

type yearRoadInput struct {
	today  time.Time
	items  map[uuid.UUID]Item
	trips  []TripSpan
	pieces []TripPieceFlag
	ledger wearLedger
}

func yearRoad(in yearRoadInput) (*YearRoad, map[uuid.UUID]*tripItemTally) {
	today := dateOnly(in.today)
	var finished []TripSpan
	for _, t := range in.trips {
		if !t.Return.After(today) {
			finished = append(finished, t)
		}
	}
	if len(finished) == 0 {
		return nil, nil
	}
	byTrip := map[uuid.UUID][]TripPieceFlag{}
	for _, p := range in.pieces {
		byTrip[p.TripID] = append(byTrip[p.TripID], p)
	}
	out := &YearRoad{}
	tally := map[uuid.UUID]*tripItemTally{}
	for _, span := range finished {
		trip := YearTrip{Span: span}
		for _, p := range byTrip[span.ID] {
			if !p.Packed && !p.Worn {
				continue
			}
			trip.CameAlong++
			t := tally[p.ItemID]
			if t == nil {
				t = &tripItemTally{}
				tally[p.ItemID] = t
			}
			t.along++
			if p.Worn || in.ledger.wornBetween(p.ItemID, span.Depart, span.Return) {
				trip.Worn++
			} else {
				t.unworn++
			}
		}
		out.Trips = append(out.Trips, trip)
		out.CameAlong += trip.CameAlong
		out.NeverWorn += trip.CameAlong - trip.Worn
	}
	if id, ok := topTripItem(tallyPickInput{items: in.items, tally: tally, keep: func(t tripItemTally) bool {
		return t.unworn == t.along && t.along >= minStowawayTrips
	}}); ok {
		out.Stowaway = &Stowaway{Item: in.items[id], Trips: tally[id].along}
	}
	return out, tally
}

type tallyPickInput struct {
	items map[uuid.UUID]Item
	tally map[uuid.UUID]*tripItemTally
	keep  func(tripItemTally) bool
	score func(tripItemTally) int
}

func topTripItem(in tallyPickInput) (uuid.UUID, bool) {
	score := in.score
	if score == nil {
		score = func(t tripItemTally) int { return t.along }
	}
	var best uuid.UUID
	found := false
	for id, t := range in.tally {
		item, known := in.items[id]
		if !known || !in.keep(*t) {
			continue
		}
		if !found || cmp.Or(cmp.Compare(score(*in.tally[best]), score(*t)), cmp.Compare(item.Name, in.items[best].Name), cmp.Compare(id.String(), best.String())) < 0 {
			best, found = id, true
		}
	}
	return best, found
}

func yearGoodbyes(items []Item, r yearRange) *YearGoodbyes {
	var left []Item
	for _, item := range items {
		if item.Archived && item.Archive.LeftOn != nil && item.Archive.LeftOn.Before(r.to) {
			left = append(left, item)
		}
	}
	summary := Leaving(left, r.from)
	if summary == nil {
		return nil
	}
	out := &YearGoodbyes{Count: summary.Count}
	for _, item := range left {
		if item.Archive.LeftOn.Before(r.from) {
			continue
		}
		out.Items = append(out.Items, item)
		if item.Archive.Why == archiveWhyWornOut {
			out.WornOut++
		}
	}
	slices.SortStableFunc(out.Items, func(a, b Item) int {
		return cmp.Or(b.Archive.LeftOn.Compare(*a.Archive.LeftOn), cmp.Compare(a.Name, b.Name))
	})
	return out
}

type yearNextInput struct {
	money   *YearMoney
	uniform *YearUniform
	colour  *ColourResolution
	items   map[uuid.UUID]Item
	tally   map[uuid.UUID]*tripItemTally
}

func yearNext(in yearNextInput) *YearNext {
	out := &YearNext{Colour: in.colour}
	if in.money != nil && len(in.money.Paying) > 0 {
		out.CostPerWear = perWearResolution(in.money.Paying[0])
	}
	if id, ok := topTripItem(tallyPickInput{
		items: in.items, tally: in.tally,
		keep:  func(t tripItemTally) bool { return t.unworn > 0 },
		score: func(t tripItemTally) int { return t.unworn },
	}); ok {
		out.Packing = &PackingResolution{Item: in.items[id], Trips: in.tally[id].unworn}
	}
	if out.CostPerWear == nil && out.Colour == nil && out.Packing == nil && in.uniform != nil {
		out.Uniform = in.uniform.Items
	}
	return out
}

func perWearResolution(row ItemPerWear) *CostPerWearResolution {
	for _, target := range perWearTargets {
		if target >= row.PerWear.Minor {
			continue
		}
		wears := row.Wears + 1
		for row.Cost.PerWear(wears).Minor >= target {
			wears++
		}
		return &CostPerWearResolution{Item: row.Item, Wears: wears - row.Wears, Target: Money{Minor: target, Currency: row.Cost.Currency}}
	}
	return nil
}

type rareColourInput struct {
	items  []Item
	worn   wornItems
	day    time.Time
	ledger wearLedger
}

func rareColour(in rareColourInput) *ColourResolution {
	worn := in.worn
	owned := map[string]bool{}
	for _, item := range in.items {
		if s := itemSwatch(item); s != "" && in.ledger.owns(item, in.day) {
			owned[s] = true
		}
	}
	if len(owned) < 2 || len(worn.byDay) == 0 {
		return nil
	}
	days := map[string]int{}
	for _, keys := range worn.byDay {
		seen := map[string]bool{}
		for _, k := range keys {
			if s := itemSwatch(worn.items[k]); s != "" && !seen[s] {
				seen[s] = true
				days[s]++
			}
		}
	}
	var best *ColourResolution
	for _, swatch := range slices.Sorted(maps.Keys(owned)) {
		p := pct(days[swatch], len(worn.byDay))
		if best == nil || days[swatch] < best.Days {
			best = &ColourResolution{Swatch: swatch, Days: days[swatch], Pct: p}
		}
	}
	if best.Pct >= maxRareColourPct {
		return nil
	}
	return best
}
