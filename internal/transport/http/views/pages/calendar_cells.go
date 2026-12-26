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

type DayConflict struct {
	Entry  service.OutfitDay
	Item   service.Item
	Shop   string
	Swap   *service.Item
	repair bool
}

func DayConflicts(entries []service.OutfitDay, day, today time.Time) []DayConflict {
	if day.Before(today) {
		return nil
	}
	var conflicts []DayConflict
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
			conflicts = append(conflicts, DayConflict{Entry: e, Item: item, repair: service.AwayForRepair(item, day, today)})
		}
	}
	return conflicts
}

func (c DayConflict) title() string {
	verb := "is"
	if strings.HasSuffix(c.Item.Name, "s") && !strings.HasSuffix(c.Item.Name, "ss") {
		verb = "are"
	}
	if !c.repair {
		return fmt.Sprintf("%s %s in the wash", c.Item.Name, verb)
	}
	shop := c.Shop
	if shop == "" {
		shop = "repair"
	}
	return fmt.Sprintf("%s %s at %s", c.Item.Name, verb, shop)
}

var smallCounts = []string{"", "the day", "two days", "three days", "four days", "five days", "six days", "seven days", "eight days", "nine days", "ten days"}

func (c DayConflict) detail() string {
	if !c.repair {
		return ""
	}
	due := c.Item.RepairDueOn
	if due == nil {
		return "No due date yet."
	}
	back := due.Format("2 Jan")
	switch days := int(due.Sub(c.Entry.Day) / (24 * time.Hour)); {
	case days < 0:
		return fmt.Sprintf("Was due back %s and isn't collected yet.", back)
	case days == 0:
		return fmt.Sprintf("Due back %s, the same day.", back)
	case days < len(smallCounts):
		return fmt.Sprintf("Due back %s, %s after this.", back, smallCounts[days])
	default:
		return fmt.Sprintf("Due back %s, %d days after this.", back, days)
	}
}

func dayAttention(entries []service.OutfitDay, day, today time.Time) string {
	conflicts := DayConflicts(entries, day, today)
	notes := make([]string, len(conflicts))
	for i, c := range conflicts {
		if c.repair {
			notes[i] = fmt.Sprintf("%s at repair", c.Item.Name)
		} else {
			notes[i] = fmt.Sprintf("%s in the wash", c.Item.Name)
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

const emptyDaysShown = 5

func (v CalendarView) emptyDaysAhead() []time.Time {
	taken := map[string]bool{}
	for _, d := range v.Days {
		taken[d.Day.Format(time.DateOnly)] = true
	}
	var empty []time.Time
	for _, d := range v.Grid {
		if len(empty) == emptyDaysShown {
			break
		}
		if d.Month() == v.Anchor.Month() && d.After(v.Today) && !taken[d.Format(time.DateOnly)] {
			empty = append(empty, d)
		}
	}
	return empty
}

func aheadForecastURL(days []time.Time) string {
	dates := make([]string, len(days))
	for i, d := range days {
		dates[i] = d.Format(time.DateOnly)
	}
	return fmt.Sprintf("/calendar/forecast?days=%s", strings.Join(dates, ","))
}

func aheadForecastID(day time.Time) string {
	return fmt.Sprintf("forecast-ahead-%s", day.Format(time.DateOnly))
}
