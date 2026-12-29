package service

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

type DayWarningKind string

const (
	WarnInWash   DayWarningKind = "in_wash"
	WarnAtRepair DayWarningKind = "at_repair"
	WarnCold     DayWarningKind = "cold"
	WarnWashDue  DayWarningKind = "wash_due"
	WarnRain     DayWarningKind = "rain"
	WarnStreak   DayWarningKind = "streak"
)

const (
	coldNoLayerMaxC = 5
	streakMinDays   = 3
)

var (
	rainShyNameWords     = []string{"sneaker", "trainer", "runner", "plimsoll", "canvas", "suede", "espadrille"}
	rainShyMaterialWords = []string{"suede", "nubuck", "canvas", "mesh"}
)

type DayWarning struct {
	Kind  DayWarningKind
	Entry OutfitDay
	Item  Item
	Days  int
	Temp  string
}

func (w DayWarning) Blocking() bool {
	switch w.Kind {
	case WarnInWash, WarnAtRepair, WarnCold:
		return true
	default:
		return false
	}
}

type DayWarningsInput struct {
	Entries  []OutfitDay
	Day      time.Time
	Today    time.Time
	Forecast *Weather
	Earlier  []OutfitDay
}

func DayWarnings(in DayWarningsInput) []DayWarning {
	if dateOnly(in.Day).Before(dateOnly(in.Today)) {
		return nil
	}
	worn := wornByDay(in.Earlier)
	var out []DayWarning
	seen := map[uuid.UUID]bool{}
	for _, e := range in.Entries {
		if e.Status != OutfitDayPlanned {
			continue
		}
		if cold, ok := coldWarning(e, in.Forecast); ok {
			out = append(out, cold)
		}
		for _, item := range e.Items {
			if seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			out = append(out, itemWarnings(itemWarningsInput{entry: e, item: item, in: in, worn: worn})...)
		}
	}
	slices.SortStableFunc(out, func(a, b DayWarning) int {
		return cmp.Compare(warningRank(a), warningRank(b))
	})
	return out
}

func warningRank(w DayWarning) int {
	if w.Blocking() {
		return 0
	}
	return 1
}

func coldWarning(e OutfitDay, forecast *Weather) (DayWarning, bool) {
	if forecast == nil || forecast.TempMax > coldNoLayerMaxC || CorePieces(e.Items)[CoreOuter] != nil {
		return DayWarning{}, false
	}
	temp := fmt.Sprintf("%.0f%s", forecast.Units.Temp(forecast.TempMax), forecast.Units.tempSymbol())
	return DayWarning{Kind: WarnCold, Entry: e, Temp: temp}, true
}

type itemWarningsInput struct {
	entry OutfitDay
	item  Item
	in    DayWarningsInput
	worn  map[time.Time]map[uuid.UUID]bool
}

func itemWarnings(iw itemWarningsInput) []DayWarning {
	item, in := iw.item, iw.in
	warn := func(kind DayWarningKind) DayWarning {
		return DayWarning{Kind: kind, Entry: iw.entry, Item: item}
	}
	var out []DayWarning
	switch {
	case AwayForRepair(item, in.Day, in.Today):
		out = append(out, warn(WarnAtRepair))
	case inWashOn(item, in.Day, in.Today):
		out = append(out, warn(WarnInWash))
	case !item.InWash && item.Laundry.AtLimit():
		out = append(out, warn(WarnWashDue))
	}
	if rainyDay(in.Forecast) && RainShy(item) {
		out = append(out, warn(WarnRain))
	}
	if item.Category == "Tops" || item.Category == "Bottoms" {
		if days := runningDays(iw.worn, item.ID, in.Day); days >= streakMinDays {
			streak := warn(WarnStreak)
			streak.Days = days
			out = append(out, streak)
		}
	}
	return out
}

func rainyDay(w *Weather) bool {
	return w != nil && (w.PrecipChance >= rainPrecipThreshold || w.Wet())
}

func RainShy(item Item) bool {
	if item.Category != "Shoes" || isBoots(item) {
		return false
	}
	name := strings.ToLower(item.Name)
	if slices.ContainsFunc(rainShyNameWords, func(w string) bool { return strings.Contains(name, w) }) {
		return true
	}
	return slices.ContainsFunc(item.Materials, func(m Material) bool {
		material := strings.ToLower(m.Name)
		return slices.ContainsFunc(rainShyMaterialWords, func(w string) bool { return strings.Contains(material, w) })
	})
}

func wornByDay(entries []OutfitDay) map[time.Time]map[uuid.UUID]bool {
	worn := map[time.Time]map[uuid.UUID]bool{}
	for _, e := range entries {
		day := dateOnly(e.Day)
		if worn[day] == nil {
			worn[day] = map[uuid.UUID]bool{}
		}
		for _, item := range e.Items {
			worn[day][item.ID] = true
		}
	}
	return worn
}

func runningDays(worn map[time.Time]map[uuid.UUID]bool, id uuid.UUID, day time.Time) int {
	days := 1
	for d := dateOnly(day).AddDate(0, 0, -1); worn[d][id]; d = d.AddDate(0, 0, -1) {
		days++
	}
	return days
}
