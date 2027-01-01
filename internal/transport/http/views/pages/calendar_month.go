package pages

import (
	"fmt"
	"time"

	"gothreads/internal/service"
)

type CalendarMonthInput struct {
	Month time.Time
	Week  time.Time
	Today time.Time
	Days  []service.OutfitDay
}

type monthStatus uint8

const (
	monthEmpty monthStatus = iota
	monthPlanned
	monthWorn
	monthAttention
)

type monthDay struct {
	Day     time.Time
	InMonth bool
	Today   bool
	Status  monthStatus
}

type monthWeek struct {
	Days  []monthDay
	Shown bool
}

func (in CalendarMonthInput) weeks() []monthWeek {
	byDay := outfitsByDay(in.Days)
	grid := MonthGrid(in.Month)
	weeks := make([]monthWeek, 0, len(grid)/7)
	for i := 0; i+7 <= len(grid); i += 7 {
		week := monthWeek{Shown: grid[i].Equal(in.Week), Days: make([]monthDay, 7)}
		for j, d := range grid[i : i+7] {
			week.Days[j] = monthDay{
				Day:     d,
				InMonth: d.Month() == in.Month.Month(),
				Today:   d.Equal(in.Today),
				Status:  dayStatus(byDay[d.Format(time.DateOnly)], d, in.Today),
			}
		}
		weeks = append(weeks, week)
	}
	return weeks
}

func dayStatus(entries []service.OutfitDay, day, today time.Time) monthStatus {
	switch {
	case len(entries) == 0:
		return monthEmpty
	case anyUnconfirmed(entries, today) || len(cellWarnings(entries, day, today)) > 0:
		return monthAttention
	case allPlanned(entries):
		return monthPlanned
	default:
		return monthWorn
	}
}

func (s monthStatus) label() string {
	switch s {
	case monthPlanned:
		return "planned"
	case monthWorn:
		return "worn"
	case monthAttention:
		return "needs attention"
	default:
		return ""
	}
}

func (s monthStatus) markClass(shown bool) string {
	switch {
	case s == monthPlanned && shown:
		return "border-ink size-3 rounded-full border-2 border-dashed"
	case s == monthPlanned:
		return "border-foreground size-3 rounded-full border-2 border-dashed"
	case s == monthWorn:
		return "bg-secondary text-ink border-ink flex size-3 items-center justify-center rounded-full border text-3xs leading-none font-bold"
	case s == monthAttention:
		return "bg-highlight text-ink border-ink flex size-3 items-center justify-center rounded-sm border text-3xs leading-none font-bold"
	default:
		return ""
	}
}

func (s monthStatus) mark() string {
	switch s {
	case monthWorn:
		return "✓"
	case monthAttention:
		return "!"
	default:
		return ""
	}
}

func (in CalendarMonthInput) url(month time.Time) string {
	return fmt.Sprintf("/calendar/month?month=%s&week=%s", month.Format("2006-01"), in.Week.Format(time.DateOnly))
}

func monthDayLabel(d monthDay) string {
	label := fmt.Sprintf("Show %s", d.Day.Format("Monday 2 January"))
	if status := d.Status.label(); status != "" {
		return fmt.Sprintf("%s, %s", label, status)
	}
	return label
}

func monthWeekClass(shown bool) string {
	if shown {
		return "bg-highlight ring-border grid grid-cols-7 rounded-xl ring-2"
	}
	return "grid grid-cols-7 rounded-xl"
}

func monthDateClass(d monthDay, shown bool) string {
	switch {
	case d.Today:
		return "bg-primary text-ink border-border flex size-6 items-center justify-center rounded-full border-2 font-bold"
	case shown:
		return "text-ink flex size-6 items-center justify-center font-semibold"
	case !d.InMonth:
		return "text-muted-foreground flex size-6 items-center justify-center"
	default:
		return "text-foreground flex size-6 items-center justify-center font-semibold"
	}
}
