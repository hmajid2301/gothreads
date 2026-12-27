package components

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

const (
	wearGridWeeks       = 12
	wearGridMobileWeeks = 8
	wearCaptionMinWears = 8
)

type WearGridInput struct {
	ItemID uuid.UUID
	Wears  []service.WearEvent
	Today     time.Time
	Month     time.Time
	Autofocus bool
}

type WearGridCell struct {
	Index   int
	Day     time.Time
	Count   int
	Wears   []service.WearEvent
	Future  bool
	Today   bool
	Outside bool
	Older   bool
}

type WearGridMonth struct {
	Month   time.Time
	Count   int
	Future  bool
	Current bool
}

type WearGridView struct {
	ItemID  uuid.UUID
	Today   time.Time
	Recent  bool
	Month   string
	Title   string
	Year    int
	Weeks   [][]WearGridCell
	Months  []WearGridMonth
	Caption   string
	Focus     int
	Autofocus bool
}

func NewWearGrid(in WearGridInput) WearGridView {
	today := dateOnly(in.Today)
	byDay := make(map[time.Time][]service.WearEvent, len(in.Wears))
	for _, w := range in.Wears {
		d := dateOnly(w.WornOn)
		byDay[d] = append(byDay[d], w)
	}

	v := WearGridView{ItemID: in.ItemID, Today: today, Recent: in.Month.IsZero(), Year: today.Year(), Autofocus: in.Autofocus}
	var first, last time.Time
	weeks := wearGridWeeks
	if v.Recent {
		last = today
		first = mondayOf(today).AddDate(0, 0, -7*(wearGridWeeks-1))
	} else {
		first = time.Date(in.Month.Year(), in.Month.Month(), 1, 0, 0, 0, 0, time.UTC)
		last = first.AddDate(0, 1, -1)
		v.Month = first.Format("2006-01")
		v.Title = first.Format("January 2006")
		weeks = int(mondayOf(last).Sub(mondayOf(first)).Hours()/24/7) + 1
	}

	start := mondayOf(first)
	v.Weeks = make([][]WearGridCell, weeks)
	for w := range v.Weeks {
		v.Weeks[w] = make([]WearGridCell, 7)
		for d := range 7 {
			day := start.AddDate(0, 0, w*7+d)
			wears := byDay[day]
			cell := WearGridCell{
				Index:   w*7 + d,
				Day:     day,
				Count:   len(wears),
				Wears:   wears,
				Future:  day.After(today),
				Today:   day.Equal(today),
				Outside: !v.Recent && (day.Before(first) || day.After(last)),
				Older:   v.Recent && w < wearGridWeeks-wearGridMobileWeeks,
			}
			v.Weeks[w][d] = cell
		}
	}
	v.Focus = wearGridFocus(v.Weeks, today, first)

	v.Months = newWearGridMonths(wearGridMonthsInput{Wears: in.Wears, Today: today, Shown: v.Month})
	v.Caption = wearCaption(in.Wears, today)
	return v
}

func wearGridFocus(weeks [][]WearGridCell, today, first time.Time) int {
	focus := -1
	for _, week := range weeks {
		for _, c := range week {
			switch {
			case c.Outside:
			case c.Day.Equal(today):
				return c.Index
			case c.Day.Equal(first):
				focus = c.Index
			}
		}
	}
	return max(focus, 0)
}

type wearGridMonthsInput struct {
	Wears []service.WearEvent
	Today time.Time
	Shown string
}

func newWearGridMonths(in wearGridMonthsInput) []WearGridMonth {
	months := make([]WearGridMonth, 12)
	for i := range months {
		m := time.Date(in.Today.Year(), time.Month(i+1), 1, 0, 0, 0, 0, time.UTC)
		months[i] = WearGridMonth{Month: m, Future: m.After(in.Today), Current: m.Format("2006-01") == in.Shown}
	}
	for _, w := range in.Wears {
		if w.WornOn.Year() == in.Today.Year() {
			months[w.WornOn.Month()-1].Count++
		}
	}
	return months
}

func wearCaption(wears []service.WearEvent, today time.Time) string {
	var parts []string
	if days := leadingWeekdays(wears); len(days) > 0 {
		names := make([]string, len(days))
		for i, d := range days {
			names[i] = fmt.Sprintf("%ss", d)
		}
		parts = append(parts, fmt.Sprintf("Mostly %s", strings.Join(names, " and ")))
	}
	if n := weeklyStreak(wears, today); n >= 2 {
		parts = append(parts, fmt.Sprintf("%d-week streak", n))
	}
	return strings.Join(parts, " · ")
}

// A weekday leads when it has at least 1.5× the wears of the next one; two
// weekdays lead together when the pair beats the third by the same margin.
func leadingWeekdays(wears []service.WearEvent) []time.Weekday {
	if len(wears) < wearCaptionMinWears {
		return nil
	}
	var counts [7]int
	for _, w := range wears {
		counts[w.WornOn.Weekday()]++
	}
	days := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}
	slices.SortStableFunc(days, func(a, b time.Weekday) int { return cmp.Compare(counts[b], counts[a]) })
	c1, c2, c3 := counts[days[0]], counts[days[1]], counts[days[2]]
	switch {
	case 2*c1 >= 3*c2:
		return days[:1]
	case c2 > 0 && 2*c2 >= 3*c3:
		return days[:2]
	default:
		return nil
	}
}

func weeklyStreak(wears []service.WearEvent, today time.Time) int {
	weeks := make(map[time.Time]bool, len(wears))
	for _, w := range wears {
		if d := dateOnly(w.WornOn); !d.After(today) {
			weeks[mondayOf(d)] = true
		}
	}
	week := mondayOf(today)
	if !weeks[week] {
		week = week.AddDate(0, 0, -7)
	}
	n := 0
	for weeks[week] {
		n++
		week = week.AddDate(0, 0, -7)
	}
	return n
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func mondayOf(t time.Time) time.Time {
	return t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
}

var wearGridWeekdays = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

var wearGridLegend = []struct {
	Label  string
	Swatch string
}{
	{"not worn", "bg-surface border-2 border-transparent"},
	{"worn", "bg-primary-light border-2 border-border"},
	{"worn twice", "bg-primary border-2 border-border"},
	{"future", "border-2 border-dashed border-border-soft"},
	{"today", "bg-surface outline-2 outline-offset-1 outline-today"},
}

var wearGridBarWidths = []string{"w-1/12", "w-2/12", "w-3/12", "w-4/12", "w-5/12", "w-6/12", "w-7/12", "w-8/12", "w-9/12", "w-10/12", "w-11/12", "w-full"}

const (
	wearGridDetailCard = "border-border bg-card shadow-sm flex items-center gap-3 rounded-2xl border-2 p-3"
	wearGridOpenDay    = "border-border bg-card text-foreground hover:bg-surface shadow-sm shrink-0 rounded-full border-2 px-3 py-1 text-xs font-semibold"
	wearGridCellBase   = "block size-8 cursor-pointer rounded-md focus-visible:outline-3 focus-visible:outline-offset-2 focus-visible:outline-primary-strong group-aria-selected:ring-3 group-aria-selected:ring-foreground group-aria-selected:ring-offset-2 group-aria-selected:ring-offset-background"
)

func wearGridData(focus int) string {
	return fmt.Sprintf("{ day: '', worn: false, label: '', focus: %d, go(i) { const el = this.$refs['c' + i]; if (el && el.getClientRects().length) { this.focus = i; el.focus(); } } }", focus)
}

type wearGridHeadLabel struct {
	Label      string
	MobileOnly bool
}

func wearGridHead(v WearGridView, w int) wearGridHeadLabel {
	week := v.Weeks[w]
	if !v.Recent {
		for _, c := range week {
			if !c.Outside {
				return wearGridHeadLabel{Label: fmt.Sprint(c.Day.Day())}
			}
		}
		return wearGridHeadLabel{}
	}
	for _, c := range week {
		if c.Day.Day() == 1 {
			return wearGridHeadLabel{Label: c.Day.Format("Jan")}
		}
	}
	switch w {
	case 0:
		return wearGridHeadLabel{Label: week[0].Day.Format("2 Jan")}
	case len(v.Weeks) - wearGridMobileWeeks:
		return wearGridHeadLabel{Label: week[0].Day.Format("2 Jan"), MobileOnly: true}
	default:
		return wearGridHeadLabel{}
	}
}

func wearGridDay(day, today time.Time) string {
	if day.Year() != today.Year() {
		return day.Format("Mon 2 Jan 2006")
	}
	return day.Format("Mon 2 Jan")
}

func wearGridTimes(n int) string {
	switch n {
	case 1:
		return ""
	case 2:
		return "twice"
	default:
		return fmt.Sprintf("%d times", n)
	}
}

func wearGridOutfits(wears []service.WearEvent) string {
	var names []string
	for _, w := range wears {
		if w.OutfitName != "" && !slices.Contains(names, w.OutfitName) {
			names = append(names, w.OutfitName)
		}
	}
	return strings.Join(names, ", ")
}

func wearGridCellLabel(c WearGridCell, today time.Time) string {
	var state string
	switch {
	case c.Future:
		state = "future"
	case c.Count == 0:
		state = "not worn"
	default:
		state = strings.TrimSpace(fmt.Sprintf("worn %s", wearGridTimes(c.Count)))
		if outfits := wearGridOutfits(c.Wears); outfits != "" {
			state = fmt.Sprintf("%s with %s", state, outfits)
		}
	}
	label := fmt.Sprintf("%s, %s", wearGridDay(c.Day, today), state)
	if c.Today {
		label = fmt.Sprintf("%s, today", label)
	}
	return label
}

func wearGridTabIndex(focus bool) string {
	if focus {
		return "0"
	}
	return "-1"
}

func wearGridPick(c WearGridCell, today time.Time) string {
	date := c.Day.Format(time.DateOnly)
	switch {
	case c.Count > 0:
		return fmt.Sprintf("day = '%s'; worn = true", date)
	case c.Future:
		return fmt.Sprintf("day = '%s'; worn = false; label = '%s · Nothing logged yet'", date, wearGridDay(c.Day, today))
	default:
		return fmt.Sprintf("day = '%s'; worn = false; label = '%s · Not worn'", date, wearGridDay(c.Day, today))
	}
}

func wearGridCellClass(c WearGridCell) string {
	fill, border := "bg-surface", "border-2 border-transparent"
	switch {
	case c.Future:
		fill, border = "bg-transparent", "border-2 border-dashed border-border-soft"
	case c.Count >= 2:
		fill, border = "bg-primary", "border-2 border-border"
	case c.Count == 1:
		fill, border = "bg-primary-light", "border-2 border-border"
	}
	if c.Today {
		border = fmt.Sprintf("%s outline-2 outline-offset-2 outline-today group-aria-selected:-outline-offset-2", border)
	}
	return fmt.Sprintf("%s %s %s", wearGridCellBase, fill, border)
}

func wearGridCellWrapClass(c WearGridCell) string {
	if c.Older {
		return "group hidden size-8 shrink-0 md:block"
	}
	return "group size-8 shrink-0"
}

type wearDayDetail struct {
	Headline string
	WornWith []service.ItemRef
}

func newWearDayDetail(c WearGridCell, today time.Time) wearDayDetail {
	what := wearGridOutfits(c.Wears)
	times := wearGridTimes(c.Count)
	switch {
	case what == "":
		what = strings.TrimSpace(fmt.Sprintf("Worn %s", times))
	case times != "":
		what = fmt.Sprintf("%s · worn %s", what, times)
	}
	d := wearDayDetail{Headline: fmt.Sprintf("%s · %s", wearGridDay(c.Day, today), what)}
	for _, w := range c.Wears {
		for _, ref := range w.WornWith {
			if !slices.ContainsFunc(d.WornWith, func(r service.ItemRef) bool { return r.ID == ref.ID }) {
				d.WornWith = append(d.WornWith, ref)
			}
		}
	}
	return d
}

func wearGridPeak(months []WearGridMonth) int {
	peak := 0
	for _, m := range months {
		peak = max(peak, m.Count)
	}
	return peak
}

func wearGridBarWidth(count, peak int) string {
	if count <= 0 || peak <= 0 {
		return ""
	}
	level := (count*len(wearGridBarWidths) + peak - 1) / peak
	return wearGridBarWidths[min(level, len(wearGridBarWidths))-1]
}

func wearGridMonthLabel(m WearGridMonth) string {
	switch m.Count {
	case 0:
		return fmt.Sprintf("%s, no wears", m.Month.Format("January"))
	case 1:
		return fmt.Sprintf("%s, 1 wear", m.Month.Format("January"))
	default:
		return fmt.Sprintf("%s, %d wears", m.Month.Format("January"), m.Count)
	}
}
