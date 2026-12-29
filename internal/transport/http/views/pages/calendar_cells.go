package pages

import (
	"fmt"
	"strings"
	"time"

	"gothreads/internal/service"
)

type cellState uint8

const (
	cellEmptyPast cellState = iota
	cellEmptyFuture
	cellWorn
	cellPlanned
	cellToday
	cellOutside
)

func monthCellState(in DayCellInput, entries []service.OutfitDay) cellState {
	if !in.InMonth {
		return cellOutside
	}
	return dayCellState(entries, in.Day, in.Today)
}

func weekCellState(in DayCellInput, entries []service.OutfitDay) cellState {
	return dayCellState(entries, in.Day, in.Today)
}

func dayCellState(entries []service.OutfitDay, day, today time.Time) cellState {
	switch {
	case day.Equal(today):
		return cellToday
	case len(entries) == 0 && day.After(today):
		return cellEmptyFuture
	case len(entries) == 0:
		return cellEmptyPast
	case allPlanned(entries):
		return cellPlanned
	default:
		return cellWorn
	}
}

func (s cellState) boxClass() string {
	switch s {
	case cellToday:
		return "border-border bg-card shadow-sm border-3"
	case cellWorn:
		return "border-border-soft bg-card border-2"
	case cellPlanned:
		return "border-border bg-card border-2 border-dashed"
	case cellEmptyFuture:
		return "border-border-soft border-2 border-dashed"
	case cellOutside:
		return "border-2 border-transparent"
	default:
		return "border-border-soft border-2"
	}
}

func monthDateClass(day, today time.Time, inMonth bool) string {
	switch {
	case day.Equal(today):
		return "bg-primary text-ink border-border flex size-6 shrink-0 items-center justify-center rounded-full border-2 font-bold"
	case !inMonth:
		return "text-muted-foreground flex size-6 shrink-0 items-center justify-center font-medium"
	default:
		return "flex size-6 shrink-0 items-center justify-center font-bold"
	}
}

func weekDateClass(day, today time.Time) string {
	if day.Equal(today) {
		return "bg-primary text-ink border-border flex size-7 items-center justify-center rounded-full border-2 text-base font-bold"
	}
	return "text-foreground flex size-7 items-center justify-center text-base font-bold"
}

func weekSlotClass(day, today time.Time) string {
	if day.After(today) {
		return "border-border text-foreground pointer-events-none relative flex min-h-12 flex-1 items-center justify-center rounded-xl border-2 border-dashed text-sm font-semibold"
	}
	return "border-border-soft text-muted-foreground pointer-events-none relative flex min-h-12 flex-1 items-center justify-center rounded-xl border-2 border-dashed text-sm font-semibold"
}

func anyWornEntry(entries []service.OutfitDay) bool {
	for _, e := range entries {
		if e.Status != service.OutfitDayPlanned {
			return true
		}
	}
	return false
}

type MonthWeek struct {
	Days    []time.Time
	Current bool
}

func MonthWeeks(grid []time.Time, today time.Time) []MonthWeek {
	weeks := make([]MonthWeek, 0, len(grid)/7)
	for i := 0; i+7 <= len(grid); i += 7 {
		days := grid[i : i+7]
		weeks = append(weeks, MonthWeek{Days: days, Current: !today.Before(days[0]) && !today.After(days[6])})
	}
	return weeks
}

func monthWeekClass(current bool) string {
	if current {
		return "bg-surface ring-border-soft grid grid-cols-7 gap-1 rounded-xl p-1 ring-2 ring-inset md:gap-2 md:rounded-2xl md:p-1.5"
	}
	return "grid grid-cols-7 gap-1 rounded-xl p-1 md:gap-2 md:rounded-2xl md:p-1.5"
}

func forecastPending(day, today time.Time) bool {
	return !day.Before(today) && day.Before(today.AddDate(0, 0, service.ForecastDays))
}

func forecastOn(forecast map[string]service.Weather, day time.Time) *service.Weather {
	if w, ok := forecast[day.Format(time.DateOnly)]; ok {
		return &w
	}
	return nil
}

type DayConflict struct {
	service.DayWarning
	Shop  string
	Swap  *service.Item
	today time.Time
}

func DayConflicts(in service.DayWarningsInput) []DayConflict {
	warnings := service.DayWarnings(in)
	conflicts := make([]DayConflict, len(warnings))
	for i, w := range warnings {
		conflicts[i] = DayConflict{DayWarning: w, today: in.Today}
	}
	return conflicts
}

func (c DayConflict) title() string {
	switch c.Kind {
	case service.WarnAtRepair:
		shop := c.Shop
		if shop == "" {
			shop = "repair"
		}
		return fmt.Sprintf("%s · at %s", c.Item.Name, shop)
	case service.WarnCold:
		return fmt.Sprintf("%s and no outer layer", c.Temp)
	case service.WarnWashDue:
		return fmt.Sprintf("%s · due a wash", c.Item.Name)
	case service.WarnRain:
		return fmt.Sprintf("%s · rain forecast", c.Item.Name)
	case service.WarnStreak:
		return fmt.Sprintf("%s · %d days running", c.Item.Name, c.Days)
	default:
		return fmt.Sprintf("%s · in the wash", c.Item.Name)
	}
}

var smallCounts = []string{"", "the day", "two days", "three days", "four days", "five days", "six days", "seven days", "eight days", "nine days", "ten days"}

func (c DayConflict) detail() string {
	switch c.Kind {
	case service.WarnAtRepair:
		return c.repairDetail()
	case service.WarnCold:
		return "Add a coat or jacket."
	case service.WarnWashDue:
		return fmt.Sprintf("Worn %d× since its last wash.", c.Item.Laundry.WearsSinceWash)
	case service.WarnRain:
		return "These will get soaked."
	default:
		return ""
	}
}

func (c DayConflict) repairDetail() string {
	due := c.Item.RepairDueOn
	if due == nil {
		return "No due date yet."
	}
	back := due.Format("2 Jan")
	switch days := daysBetween(c.Entry.Day, *due); {
	case daysBetween(c.today, *due) < 0:
		return fmt.Sprintf("Was due back %s, not collected yet.", back)
	case days < 0:
		return fmt.Sprintf("Due back today (%s), not collected yet.", back)
	case days == 0:
		return fmt.Sprintf("Due back %s, the same day.", back)
	case days < len(smallCounts):
		return fmt.Sprintf("Due back %s, %s after this.", back, smallCounts[days])
	default:
		return fmt.Sprintf("Due back %s, %d days after this.", back, days)
	}
}

func daysBetween(from, to time.Time) int {
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return int(day(to).Sub(day(from)) / (24 * time.Hour))
}

func warningNote(w service.DayWarning) string {
	switch w.Kind {
	case service.WarnAtRepair:
		return fmt.Sprintf("%s at repair", w.Item.Name)
	case service.WarnCold:
		return fmt.Sprintf("%s and no outer layer", w.Temp)
	case service.WarnWashDue:
		return fmt.Sprintf("%s due a wash", w.Item.Name)
	case service.WarnRain:
		return fmt.Sprintf("%s in the rain", w.Item.Name)
	case service.WarnStreak:
		return fmt.Sprintf("%s %d days running", w.Item.Name, w.Days)
	default:
		return fmt.Sprintf("%s in the wash", w.Item.Name)
	}
}

func warningNotes(warnings []service.DayWarning) string {
	notes := make([]string, len(warnings))
	for i, w := range warnings {
		notes[i] = warningNote(w)
	}
	return strings.Join(notes, " · ")
}

func cellWarnings(entries []service.OutfitDay, day, today time.Time) []service.DayWarning {
	return service.DayWarnings(service.DayWarningsInput{Entries: entries, Day: day, Today: today})
}

func anyBlocking(warnings []service.DayWarning) bool {
	for _, w := range warnings {
		if w.Blocking() {
			return true
		}
	}
	return false
}

type calendarSummary struct {
	logged, elapsed, ahead int
}

func (v CalendarView) summary() calendarSummary {
	worn := map[string]bool{}
	for _, d := range v.Days {
		if d.Status != service.OutfitDayPlanned {
			worn[d.Day.Format(time.DateOnly)] = true
		}
	}
	s := calendarSummary{ahead: len(v.FillDates())}
	for _, d := range v.Grid {
		if !v.inRange(d) || d.After(v.Today) {
			continue
		}
		s.elapsed++
		if worn[d.Format(time.DateOnly)] {
			s.logged++
		}
	}
	return s
}

func (v CalendarView) FillDates() []time.Time {
	taken := map[string]bool{}
	for _, d := range v.Days {
		taken[d.Day.Format(time.DateOnly)] = true
	}
	var empty []time.Time
	for _, d := range v.daysAhead() {
		if !taken[d.Format(time.DateOnly)] {
			empty = append(empty, d)
		}
	}
	return empty
}

func (v CalendarView) daysAhead() []time.Time {
	var ahead []time.Time
	for _, d := range v.Grid {
		if v.inRange(d) && d.After(v.Today) {
			ahead = append(ahead, d)
		}
	}
	return ahead
}

func (v CalendarView) fillWhy() string {
	switch {
	case len(v.daysAhead()) > 0:
		return "Every day ahead has an outfit."
	case v.Week:
		return "No days left to plan this week."
	default:
		return "No days left to plan this month."
	}
}
