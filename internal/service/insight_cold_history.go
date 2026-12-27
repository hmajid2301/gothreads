package service

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

const coldHistoryNamed = 2

type ColdHistory struct {
	Day   time.Time
	LowC  float64
	Units Units
	Basis WeatherLocationBasis
	Items []ItemRef
}

func (h ColdHistory) Summary() string {
	names := make([]string, len(h.Items))
	for i, item := range h.Items {
		names[i] = item.Name
	}
	var worn string
	switch {
	case len(names) == 1:
		worn = fmt.Sprintf("the %s", names[0])
	case len(names) <= coldHistoryNamed:
		worn = strings.Join(names, " and ")
	default:
		worn = fmt.Sprintf("%s and %d more", strings.Join(names[:coldHistoryNamed], ", "), len(names)-coldHistoryNamed)
	}
	return fmt.Sprintf("Last time it was this cold, you wore %s.", worn)
}

func (h ColdHistory) DayLine() string {
	return fmt.Sprintf("%s · daily low %s", h.Day.Format("2 Jan 2006"), ExplicitRecordedTemperature(h.LowC, h.Units))
}

func (h ColdHistory) Assumed() bool {
	return h.Basis == WeatherHomeAssumed
}

func coldHistoryDays(today time.Time, wears []ItemWear) []time.Time {
	seen := map[time.Time]bool{}
	for _, w := range wears {
		if day := civilDay(w.WornOn); day.Before(today) {
			seen[day] = true
		}
	}
	return slices.SortedFunc(maps.Keys(seen), time.Time.Compare)
}

func lastColdWear(in RuleInput, target Weather) *ColdHistory {
	if len(in.RecordedWeather) == 0 {
		return nil
	}
	byID := make(map[uuid.UUID]Item, len(in.Items)+len(in.Archived))
	for _, item := range slices.Concat(in.Items, in.Archived) {
		byID[item.ID] = item
	}
	worn := map[time.Time]map[uuid.UUID]Item{}
	for _, w := range in.ItemWears {
		day := civilDay(w.WornOn)
		item, ok := byID[w.ItemID]
		if !ok || !day.Before(in.Today) {
			continue
		}
		if worn[day] == nil {
			worn[day] = map[uuid.UUID]Item{}
		}
		worn[day][item.ID] = item
	}
	for _, day := range slices.Backward(slices.SortedFunc(maps.Keys(worn), time.Time.Compare)) {
		w, ok := in.RecordedWeather[day]
		if !ok || w.TempMinC > target.TempMin {
			continue
		}
		return &ColdHistory{Day: day, LowC: w.TempMinC, Units: target.Units, Basis: w.LocationBasis, Items: coldHistoryRefs(worn[day])}
	}
	return nil
}

func coldHistoryRefs(items map[uuid.UUID]Item) []ItemRef {
	sorted := slices.SortedFunc(maps.Values(items), func(a, b Item) int {
		return cmp.Or(
			cmp.Compare(boolRank(!outdoorOuterwear(a)), boolRank(!outdoorOuterwear(b))),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			cmp.Compare(a.ID.String(), b.ID.String()),
		)
	})
	refs := make([]ItemRef, len(sorted))
	for i, item := range sorted {
		note := ""
		if item.Archived {
			note = "Archived"
		}
		refs[i] = itemRef(item, note)
	}
	return refs
}

func outdoorOuterwear(item Item) bool {
	return item.Category == "Outerwear" && hintLayer(item)
}

func civilDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
