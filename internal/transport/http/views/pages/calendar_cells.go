package pages

import (
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

type cellState uint8

const (
	cellEmptyPast cellState = iota
	cellEmptyFuture
	cellWorn
	cellPlanned
	cellToday
)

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
		return "border-border bg-card shadow-card border-3"
	case cellWorn:
		return "border-border-soft bg-card border-2"
	case cellPlanned:
		return "border-border border-2 border-dashed"
	case cellEmptyFuture:
		return "border-border-soft border-2 border-dashed"
	default:
		return "border-border-soft border-2"
	}
}

func monthDateClass(day, today time.Time, inMonth bool) string {
	switch {
	case day.Equal(today):
		return "bg-primary text-ink border-border flex size-6 items-center justify-center rounded-full border-2 font-bold"
	case !inMonth:
		return "text-muted-foreground flex size-6 items-center justify-center font-bold"
	default:
		return "flex size-6 items-center justify-center font-bold"
	}
}

func entryBarClass(entry service.OutfitDay) string {
	if entry.Status == service.OutfitDayPlanned {
		return "block opacity-50"
	}
	return "block"
}

func anyWorn(entries []service.OutfitDay) bool {
	for _, e := range entries {
		if e.Status != service.OutfitDayPlanned {
			return true
		}
	}
	return false
}

func dayAttention(entries []service.OutfitDay, day, today time.Time) string {
	if day.Before(today) {
		return ""
	}
	var notes []string
	seen := map[uuid.UUID]bool{}
	for _, e := range entries {
		if e.Status != service.OutfitDayPlanned {
			continue
		}
		for _, item := range e.Items {
			if seen[item.ID] || !service.Unavailable(item, day, today) {
				continue
			}
			seen[item.ID] = true
			if service.AwayForRepair(item, day, today) {
				notes = append(notes, fmt.Sprintf("%s at repair", item.Name))
			} else {
				notes = append(notes, fmt.Sprintf("%s in the wash", item.Name))
			}
		}
	}
	return strings.Join(notes, " · ")
}

func (v CalendarView) loggedDays() (int, int) {
	worn := map[string]bool{}
	for _, d := range v.Days {
		if d.Status != service.OutfitDayPlanned {
			worn[d.Day.Format(time.DateOnly)] = true
		}
	}
	logged, elapsed := 0, 0
	for _, d := range v.Grid {
		if d.Month() != v.Anchor.Month() || d.After(v.Today) {
			continue
		}
		elapsed++
		if worn[d.Format(time.DateOnly)] {
			logged++
		}
	}
	return logged, elapsed
}
