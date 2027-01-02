package pages

import (
	"fmt"
	"time"

	"gothreads/internal/service"
)

type CalendarMonthInput struct {
	Month    time.Time
	Week     time.Time
	Today    time.Time
	Selected time.Time
	Days     []service.OutfitDay
}

type monthStatus uint8

const (
	monthEmpty monthStatus = iota
	monthPlanned
	monthWorn
	monthAttention
)

type monthDay struct {
	Day      time.Time
	InMonth  bool
	Today    bool
	Selected bool
	Status   monthStatus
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
				Today:    d.Equal(in.Today),
				Selected: d.Equal(in.Selected),
				Status:   dayStatus(byDay[d.Format(time.DateOnly)], d, in.Today),
			}
		}
		weeks = append(weeks, week)
	}
	return weeks
}

// The day's main outfit decides; only problems that stop a plan being worn need a look.
func dayStatus(entries []service.OutfitDay, day, today time.Time) monthStatus {
	switch {
	case len(entries) == 0:
		return monthEmpty
	case entries[0].Status == service.OutfitDayWorn:
		return monthWorn
	case anyUnconfirmed(entries, today) || anyBlocking(cellWarnings(entries, day, today)):
		return monthAttention
	default:
		return monthPlanned
	}
}

func (s monthStatus) label() string {
	switch s {
	case monthPlanned:
		return "planned"
	case monthWorn:
		return "worn"
	case monthAttention:
		return "needs a look"
	default:
		return ""
	}
}

func (in CalendarMonthInput) url(month time.Time) string {
	u := fmt.Sprintf("/calendar/month?month=%s&week=%s", month.Format("2006-01"), in.Week.Format(time.DateOnly))
	if in.Selected.IsZero() {
		return u
	}
	return fmt.Sprintf("%s&day=%s", u, in.Selected.Format(time.DateOnly))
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
		return "bg-surface -mx-1 grid grid-cols-7 gap-1 rounded-xl p-1"
	}
	return "grid grid-cols-7 gap-1"
}

func monthTileClass(d monthDay) string {
	base := "relative grid h-9 place-items-center rounded-lg border-2 text-sm font-semibold tabular-nums transition-transform duration-150 ease-out hover:-translate-y-0.5"
	var fill string
	switch d.Status {
	case monthWorn:
		fill = "bg-secondary text-ink border-border"
	case monthPlanned, monthAttention:
		fill = "border-border border-dashed text-foreground"
	default:
		fill = "hover:bg-surface border-transparent text-foreground"
	}
	if !d.InMonth && d.Status != monthWorn {
		fill = fmt.Sprintf("%s text-muted-foreground", fill)
	}
	if d.Selected {
		fill = fmt.Sprintf("%s outline-primary outline-3 outline-offset-1", fill)
	}
	return fmt.Sprintf("%s %s", base, fill)
}

func monthNumberClass(d monthDay) string {
	if d.Today {
		return "bg-primary text-ink grid size-7 place-items-center rounded-full font-bold"
	}
	return "grid size-7 place-items-center"
}
