package pages

import (
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

type glanceInput struct {
	Month time.Time
	Open  time.Time
	Today time.Time
	Days  []service.OutfitDay
}

type glanceDay struct {
	Day     time.Time
	Piece   *service.Item
	Planned bool
	InMonth bool
	Today   bool
}

type glanceWeek struct {
	Days    []glanceDay
	Open    bool
	Current bool
	Href    string
	Label   string
}

func monthGlance(in glanceInput) []glanceWeek {
	month := firstOfMonth(in.Month)
	byDay := outfitsByDay(in.Days)
	pieces := signaturePieces(in.Days, month)
	weeks := MonthWeeks(MonthGrid(month), in.Today)
	glance := make([]glanceWeek, len(weeks))
	for i, w := range weeks {
		first, last := w.Days[0], w.Days[len(w.Days)-1]
		g := glanceWeek{
			Open:    !in.Open.Before(first) && !in.Open.After(last),
			Current: w.Current,
			Href:    fmt.Sprintf("/calendar?view=week&date=%s", latest(first, month).Format(time.DateOnly)),
			Label:   glanceLabel(first, last, w.Current),
			Days:    make([]glanceDay, len(w.Days)),
		}
		for j, d := range w.Days {
			key := d.Format(time.DateOnly)
			gd := glanceDay{Day: d, InMonth: d.Month() == month.Month(), Today: d.Equal(in.Today)}
			if piece, ok := pieces[key]; ok {
				gd.Piece = &piece
				gd.Planned = allPlanned(byDay[key])
			}
			g.Days[j] = gd
		}
		glance[i] = g
	}
	return glance
}

func signaturePieces(days []service.OutfitDay, month time.Time) map[string]service.Item {
	worn := map[uuid.UUID]map[string]bool{}
	for _, d := range days {
		if d.Day.Year() != month.Year() || d.Day.Month() != month.Month() {
			continue
		}
		key := d.Day.Format(time.DateOnly)
		for _, item := range d.Items {
			if worn[item.ID] == nil {
				worn[item.ID] = map[string]bool{}
			}
			worn[item.ID][key] = true
		}
	}
	pieces := map[string]service.Item{}
	best := map[string]int{}
	for _, d := range days {
		key := d.Day.Format(time.DateOnly)
		for _, item := range d.Items {
			n := len(worn[item.ID])
			if current, ok := best[key]; ok && n >= current {
				continue
			}
			best[key] = n
			pieces[key] = item
		}
	}
	return pieces
}

func glanceLabel(first, last time.Time, current bool) string {
	if current {
		return "This week"
	}
	return fmt.Sprintf("%s – %s", first.Format("2 Jan"), last.Format("2 Jan"))
}

func firstOfMonth(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
