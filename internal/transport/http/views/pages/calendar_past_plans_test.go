package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitDayCellNotConfirmed(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	entry := func(day time.Time, status service.OutfitDayStatus) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: "Office Oxford", Status: status}
	}

	tests := []struct {
		name  string
		entry service.OutfitDay
		want  bool
	}{
		{name: "past planned day is not confirmed", entry: entry(today.AddDate(0, 0, -2), service.OutfitDayPlanned), want: true},
		{name: "today's plan is still a plan", entry: entry(today, service.OutfitDayPlanned)},
		{name: "future plan is still a plan", entry: entry(today.AddDate(0, 0, 2), service.OutfitDayPlanned)},
		{name: "worn past day is confirmed", entry: entry(today.AddDate(0, 0, -2), service.OutfitDayWorn)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayCell(pages.DayCellInput{Day: tt.entry.Day, Today: today, InMonth: true, Entries: []service.OutfitDay{tt.entry}}))

			if tt.want {
				assert.Contains(t, html, "Not confirmed")
				assert.Contains(t, html, `data-not-confirmed`)
				return
			}
			assert.NotContains(t, html, "Not confirmed")
		})
	}
}

func TestUnitDayPaneNotConfirmed(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		day      time.Time
		status   service.OutfitDayStatus
		want     []string
		missing  []string
		wantSkip bool
	}{
		{
			name: "past plan offers mark worn and didn't wear it", day: today.AddDate(0, 0, -3), status: service.OutfitDayPlanned,
			want: []string{"Not confirmed", "Mark worn", "Didn't wear it"}, missing: []string{">Planned<"}, wantSkip: true,
		},
		{
			name: "today's plan offers mark worn only", day: today, status: service.OutfitDayPlanned,
			want: []string{"Planned", "Mark worn"}, missing: []string{"Not confirmed", "Didn't wear it"},
		},
		{
			name: "future plan offers neither", day: today.AddDate(0, 0, 3), status: service.OutfitDayPlanned,
			want: []string{"Planned"}, missing: []string{"Not confirmed", "Mark worn", "Didn't wear it"},
		},
		{
			name: "worn day is just worn", day: today.AddDate(0, 0, -3), status: service.OutfitDayWorn,
			want: []string{"Worn"}, missing: []string{"Not confirmed", "Mark worn", "Didn't wear it"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			entry := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: tt.day, OutfitName: "Office Oxford", Status: tt.status}

			html := render(t, pages.DayPane(pages.DayPaneInput{Day: tt.day, Cutoff: today, Entries: []service.OutfitDay{entry}}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			skipURL := fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s"`, tt.day.Format(time.DateOnly), entry.ID)
			if tt.wantSkip {
				assert.Contains(t, html, "skipped: true")
				assert.Contains(t, html, skipURL)
			}
		})
	}
}

func TestUnitPastPlansCard(t *testing.T) {
	t.Parallel()

	plan := func(daysAgo int, name string) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: time.Date(2026, 12, 25-daysAgo, 0, 0, 0, 0, time.UTC), OutfitName: name, Status: service.OutfitDayPlanned}
	}
	first, second := plan(1, "Office Oxford"), plan(3, "Sofa Joggers")
	many := []service.OutfitDay{first, second, plan(4, "Third"), plan(5, "Fourth"), plan(6, "Fifth")}

	tests := []struct {
		name    string
		plans   []service.OutfitDay
		want    []string
		missing []string
	}{
		{name: "no plans renders nothing", missing: []string{"past-plans"}},
		{
			name:  "lists each plan with mark worn and didn't wear it",
			plans: []service.OutfitDay{first, second},
			want: []string{
				`id="past-plans"`, `hx-get="/calendar/past-plans"`, "calendar-day-changed from:body",
				"Did you wear these?", "Office Oxford", "Thursday 24 December", "Sofa Joggers", "data-outfit-collage",
				fmt.Sprintf(`hx-post="/calendar/days/2026-12-24/entries/%s/worn"`, first.ID),
				fmt.Sprintf(`hx-delete="/calendar/days/2026-12-22/entries/%s"`, second.ID),
				"Wore it<span", ">Didn't<span", "See all on the calendar",
			},
			missing: []string{"more on the calendar", "bg-secondary"},
		},
		{
			name:    "caps the list and points at the calendar for the rest",
			plans:   many,
			want:    []string{"Third", "+2 more on the calendar"},
			missing: []string{"Fourth", "Fifth"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.PastPlansCard(tt.plans))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
