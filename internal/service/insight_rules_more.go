package service

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	resoleWears      = 100
	spendSpikeFactor = 2
	spendSpikeMinor  = 5000
	spendMonths      = 12
	coldSnapDays     = 7
	freezingC        = 0
	tenths           = 10
	shoesCategory    = "Shoes"
	shoeRepairKind   = "shoe_repair"
)

var warmthOrder = []string{"Coat", "Jacket", "Raincoat", ""}

func repairDue(in RuleInput) []Insight {
	resoles := map[uuid.UUID]Repair{}
	for _, r := range in.Repairs {
		if r.Kind != shoeRepairKind || r.DoneOn == nil {
			continue
		}
		if last, ok := resoles[r.ItemID]; !ok || r.DoneOn.After(*last.DoneOn) {
			resoles[r.ItemID] = r
		}
	}
	type due struct {
		item   Item
		resole Repair
		wears  int
	}
	var found []due
	for _, item := range in.Items {
		resole, ok := resoles[item.ID]
		if !ok || item.Category != shoesCategory || item.Archived || item.IsDraft || item.AtRepair {
			continue
		}
		doneOn, wears := dateOnly(*resole.DoneOn), 0
		for _, w := range in.ItemWears {
			if w.ItemID == item.ID && w.WornOn.After(doneOn) {
				wears++
			}
		}
		if wears >= resoleWears {
			found = append(found, due{item: item, resole: resole, wears: wears})
		}
	}
	slices.SortFunc(found, func(a, b due) int {
		return cmp.Or(cmp.Compare(b.wears, a.wears), cmp.Compare(a.item.Name, b.item.Name))
	})

	out := make([]Insight, 0, len(found))
	for _, d := range found {
		facts := []InsightFact{
			{Label: "Last resole", Value: d.resole.DoneOn.Format(dayLabel)},
			{Label: "Wears since", Value: fmt.Sprint(d.wears)},
		}
		if d.resole.DoneBy != "" {
			facts = append(facts, InsightFact{Label: "Done by", Value: d.resole.DoneBy})
		}
		out = append(out, Insight{
			Key:      fmt.Sprintf("%s:%s:%s", RuleRepairDue, d.item.ID, d.resole.ID),
			Rule:     RuleRepairDue,
			Headline: fmt.Sprintf("Resole time for the %s", d.item.Name),
			Evidence: fmt.Sprintf("%s since the last resole", plural(d.wears, "wear")),
			Badge:    fmt.Sprint(d.wears),
			Why:      fmt.Sprintf("Shoes you've worn %d times or more since their last resole.", resoleWears),
			Items:    []ItemRef{itemRef(d.item, "")},
			Facts:    facts,
			Action: InsightAction{
				Label: "Log a repair", Modal: fmt.Sprintf("/items/%s/repairs/new?mode=away", d.item.ID), Href: fmt.Sprintf("/items/%s", d.item.ID),
				Record: "logged_repair", ClearsOnSuccess: true,
			},
		})
	}
	return out
}

type monthSpend struct {
	currency string
	month    int64
	past     int64
	items    []Item
}

func spendSpike(in RuleInput) []Insight {
	month := time.Date(in.Today.Year(), in.Today.Month(), 1, 0, 0, 0, 0, time.UTC)
	from := month.AddDate(0, -spendMonths, 0)
	byCurrency := map[string]*monthSpend{}
	for _, item := range slices.Concat(in.Items, in.Archived) {
		if item.IsDraft || item.Price == nil || item.AcquiredOn == nil {
			continue
		}
		on := dateOnly(*item.AcquiredOn)
		if on.Before(from) || on.After(in.Today) {
			continue
		}
		s, ok := byCurrency[item.Price.Currency]
		if !ok {
			s = &monthSpend{currency: item.Price.Currency}
			byCurrency[item.Price.Currency] = s
		}
		if on.Before(month) {
			s.past += item.Price.Minor
			continue
		}
		s.month += item.Price.Minor
		s.items = append(s.items, item)
	}

	var spike *monthSpend
	for _, s := range byCurrency {
		if s.month < spendSpikeMinor || s.past <= 0 || s.month*spendMonths < spendSpikeFactor*s.past {
			continue
		}
		if spike == nil || cmp.Or(cmp.Compare(s.month, spike.month), cmp.Compare(spike.currency, s.currency)) > 0 {
			spike = s
		}
	}
	if spike == nil {
		return nil
	}

	slices.SortFunc(spike.items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(b.Price.Minor, a.Price.Minor), cmp.Compare(a.Name, b.Name))
	})
	refs := make([]ItemRef, len(spike.items))
	for i, item := range spike.items {
		refs[i] = itemRef(item, insightMoney(*item.Price))
	}
	ratio := spendRatio(spike.month, spike.past)
	total := Money{Minor: spike.month, Currency: spike.currency}
	return []Insight{{
		Key:      fmt.Sprintf("%s:%s", RuleSpendSpike, in.Today.Format("2006-01")),
		Rule:     RuleSpendSpike,
		Headline: fmt.Sprintf("%s spend is %s your average", in.Today.Month(), ratio),
		Evidence: fmt.Sprintf("%s on %s", insightMoney(total), plural(len(spike.items), "piece")),
		Badge:    cmp.Or(currencySymbol(spike.currency), spike.currency),
		Why:      fmt.Sprintf("What you've bought this month is at least %d× your monthly average over the last %d months.", spendSpikeFactor, spendMonths),
		Items:    refs,
		Facts: []InsightFact{
			{Label: "This month", Value: insightMoney(total)},
			{Label: "Monthly average", Value: insightMoney(Money{Minor: spike.past / spendMonths, Currency: spike.currency})},
			{Label: "Pieces", Value: fmt.Sprint(len(spike.items))},
		},
		Action: InsightAction{Label: "See them", Href: "/wardrobe?sort=newest", Record: "seen", ClearsOnSuccess: true},
	}}
}

func spendRatio(month, past int64) string {
	r := month * spendMonths * tenths / past
	if r%tenths == 0 {
		return fmt.Sprintf("%d×", r/tenths)
	}
	return fmt.Sprintf("%d.%d×", r/tenths, r%tenths)
}

type forecastDay struct {
	on      time.Time
	weather Weather
}

func coldForecast(today time.Time, forecast map[string]Weather) (cold []forecastDay, coldest forecastDay) {
	for i := range coldSnapDays {
		on := today.AddDate(0, 0, i)
		if w, ok := forecast[on.Format(time.DateOnly)]; ok && w.TempMin <= freezingC {
			cold = append(cold, forecastDay{on: on, weather: w})
		}
	}
	if len(cold) == 0 {
		return nil, forecastDay{}
	}
	coldest = cold[0]
	for _, d := range cold[1:] {
		if d.weather.TempMin < coldest.weather.TempMin {
			coldest = d
		}
	}
	return cold, coldest
}

func coldSnap(in RuleInput) []Insight {
	cold, coldest := coldForecast(in.Today, in.Forecast)
	if len(cold) == 0 {
		return nil
	}
	first := cold[0]

	low := degrees(coldest.weather)
	headline := fmt.Sprintf("Freezing from %s, %s by %s", dayWord(first.on, in.Today), low, dayWord(coldest.on, in.Today))
	switch {
	case len(cold) == 1:
		when := dayWord(first.on, in.Today)
		if daysBetween(in.Today, first.on) > 1 {
			when = fmt.Sprintf("on %s", when)
		}
		headline = fmt.Sprintf("Freezing %s, down to %s", when, low)
	case coldest.on.Equal(first.on):
		headline = fmt.Sprintf("Freezing from %s, down to %s", dayWord(first.on, in.Today), low)
	}

	card := Insight{
		Key:      fmt.Sprintf("%s:%s", RuleColdSnap, first.on.Format(isoDay)),
		Rule:     RuleColdSnap,
		Headline: headline,
		Evidence: fmt.Sprintf("%s at or below freezing", plural(len(cold), "day")),
		Badge:    low,
		Why:      fmt.Sprintf("The forecast for your location drops to freezing in the next %d days.", coldSnapDays),
		Facts: []InsightFact{
			{Label: "Freezing days", Value: fmt.Sprint(len(cold))},
			{Label: "Coldest", Value: fmt.Sprintf("%s %s", low, coldest.on.Format("Mon"))},
		},
		Action: InsightAction{Label: "Plan the week", Href: "/calendar", Record: "planned", ClearsOnSuccess: true},
	}
	if layer, ok := warmestLayer(in.Items); ok {
		status := "ready"
		switch {
		case layer.AtRepair:
			status = "at repair"
		case layer.InWash:
			status = "in the wash"
		}
		card.Evidence = fmt.Sprintf("Your warmest %s, the %s, is %s", layerWord(layer), layer.Name, status)
		card.Items = []ItemRef{itemRef(layer, status)}
	}
	card.LastCold = lastColdWear(in, coldest.weather.Units)
	return []Insight{card}
}

func warmestLayer(items []Item) (Item, bool) {
	warmth := func(item Item) int {
		if i := slices.Index(warmthOrder, item.OuterwearType); i >= 0 {
			return i
		}
		return len(warmthOrder)
	}
	var layers []Item
	for _, item := range items {
		if item.Category == "Outerwear" && !item.Archived && !item.IsDraft && hintLayer(item) {
			layers = append(layers, item)
		}
	}
	if len(layers) == 0 {
		return Item{}, false
	}
	return slices.MinFunc(layers, func(a, b Item) int {
		return cmp.Or(cmp.Compare(warmth(a), warmth(b)), cmp.Compare(b.WearCount, a.WearCount), cmp.Compare(a.Name, b.Name))
	}), true
}

func degrees(w Weather) string {
	v := int(math.Round(w.Units.Temp(w.TempMin)))
	if v < 0 {
		return fmt.Sprintf("−%d°", -v)
	}
	return fmt.Sprintf("%d°", v)
}

func dayWord(day, today time.Time) string {
	switch daysBetween(today, day) {
	case 0:
		return "today"
	case 1:
		return "tomorrow"
	default:
		return day.Weekday().String()
	}
}
