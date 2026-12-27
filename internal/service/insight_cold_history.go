package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

const coldHistoryNamed = 2

type ColdWearInput struct {
	UserID     uuid.UUID
	Today      time.Time
	TargetLowC float64
}

type ColdWearMatch struct {
	Day     time.Time
	LowC    float64
	Basis   WeatherLocationBasis
	ItemIDs []uuid.UUID
}

type ColdWearReader interface {
	LatestColdWear(context.Context, ColdWearInput) (*ColdWearMatch, error)
}

type RecordedWeatherWithColdWear struct {
	*RecordedWeatherService
	ColdWearReader
}

func NewRecordedWeatherWithColdWear(reader interface {
	RecordedWeatherReader
	ColdWearReader
},
) *RecordedWeatherWithColdWear {
	return &RecordedWeatherWithColdWear{RecordedWeatherService: NewRecordedWeatherService(reader), ColdWearReader: reader}
}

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

func lastColdWear(in RuleInput, units Units) *ColdHistory {
	match := in.ColdWear
	if match == nil {
		return nil
	}
	ids := make(map[uuid.UUID]struct{}, len(match.ItemIDs))
	for _, id := range match.ItemIDs {
		ids[id] = struct{}{}
	}
	items := make([]Item, 0, len(ids))
	for _, wardrobe := range [][]Item{in.Items, in.Archived} {
		for _, item := range wardrobe {
			if _, ok := ids[item.ID]; ok {
				items = append(items, item)
			}
		}
	}
	if len(items) == 0 {
		return nil
	}
	return &ColdHistory{Day: match.Day, LowC: match.LowC, Units: units, Basis: match.Basis, Items: coldHistoryRefs(items)}
}

func coldHistoryRefs(items []Item) []ItemRef {
	slices.SortFunc(items, func(a, b Item) int {
		return cmp.Or(
			cmp.Compare(boolRank(!outdoorOuterwear(a)), boolRank(!outdoorOuterwear(b))),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			cmp.Compare(a.ID.String(), b.ID.String()),
		)
	})
	refs := make([]ItemRef, len(items))
	for i, item := range items {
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
