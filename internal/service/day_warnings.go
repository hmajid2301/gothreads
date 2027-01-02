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

	DayWarningLookbackDays = 14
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

func (w DayWarning) Note() string {
	switch w.Kind {
	case WarnAtRepair:
		return fmt.Sprintf("%s at repair", w.Item.Name)
	case WarnCold:
		return fmt.Sprintf("%s and no outer layer", w.Temp)
	case WarnWashDue:
		return fmt.Sprintf("%s due a wash", w.Item.Name)
	case WarnRain:
		return fmt.Sprintf("%s in the rain", w.Item.Name)
	case WarnStreak:
		return fmt.Sprintf("%s %d days running", w.Item.Name, w.Days)
	default:
		return fmt.Sprintf("%s in the wash", w.Item.Name)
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
		if cold, ok := coldWarning(e, in.Forecast); ok && !e.Indoors() {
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

type RangeWarningsInput struct {
	// Days should reach back DayWarningLookbackDays before From so streaks are counted.
	Days     []OutfitDay
	From     time.Time
	To       time.Time
	Today    time.Time
	Forecast map[string]Weather
}

type DatedWarnings struct {
	Day      time.Time
	Warnings []DayWarning
}

func RangeWarnings(in RangeWarningsInput) []DatedWarnings {
	from := dateOnly(in.From)
	if today := dateOnly(in.Today); from.Before(today) {
		from = today
	}
	var out []DatedWarnings
	for day := from; !day.After(dateOnly(in.To)); day = day.AddDate(0, 0, 1) {
		var entries, earlier []OutfitDay
		for _, e := range in.Days {
			switch d := dateOnly(e.Day); {
			case d.Equal(day):
				entries = append(entries, e)
			case d.Before(day):
				earlier = append(earlier, e)
			}
		}
		var forecast *Weather
		if w, ok := in.Forecast[day.Format(time.DateOnly)]; ok {
			forecast = &w
		}
		out = append(out, DatedWarnings{Day: day, Warnings: DayWarnings(DayWarningsInput{
			Entries: entries, Day: day, Today: in.Today, Forecast: forecast, Earlier: earlier,
		})})
	}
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
	if rainyDay(in.Forecast) && RainShy(item) && !iw.entry.Indoors() {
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
	return w != nil && w.PrecipChance >= rainPrecipThreshold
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
