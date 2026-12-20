package components

import (
	"fmt"
	"time"
)

type WearCalendarInput struct {
	Dates []time.Time
	Today time.Time
	Weeks int
}

type WearCell struct {
	Day    time.Time
	Count  int
	Future bool
}

func WearWeeks(in WearCalendarInput) [][]WearCell {
	counts := make(map[string]int, len(in.Dates))
	for _, d := range in.Dates {
		counts[d.Format(time.DateOnly)]++
	}
	today := time.Date(in.Today.Year(), in.Today.Month(), in.Today.Day(), 0, 0, 0, 0, time.UTC)
	weekStart := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	oldest := weekStart.AddDate(0, 0, -7*(in.Weeks-1))

	weeks := make([][]WearCell, in.Weeks)
	for w := range weeks {
		weeks[w] = make([]WearCell, 7)
		for d := range 7 {
			day := oldest.AddDate(0, 0, w*7+d)
			weeks[w][d] = WearCell{Day: day, Count: counts[day.Format(time.DateOnly)], Future: day.After(today)}
		}
	}
	return weeks
}

func wearCellClass(count int) string {
	switch {
	case count >= 2:
		return "bg-primary ring-1 ring-ink"
	case count == 1:
		return "bg-primary-light ring-1 ring-ink"
	default:
		return "bg-border-soft"
	}
}

func wearCellTitle(c WearCell) string {
	return fmt.Sprintf("%s · worn %d×", c.Day.Format("2 Jan 2006"), c.Count)
}

func wearCellURL(c WearCell) string {
	return fmt.Sprintf("/calendar?date=%s", c.Day.Format(time.DateOnly))
}
