package pages_test

import (
	"fmt"
	"strings"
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
		name   string
		entry  service.OutfitDay
		label  string
		status string
	}{
		{name: "past planned day is not confirmed", entry: entry(today.AddDate(0, 0, -2), service.OutfitDayPlanned), label: ">Not confirmed<", status: `data-status="planned"`},
		{name: "today's plan is still a plan", entry: entry(today, service.OutfitDayPlanned), label: ">Planned<", status: `data-status="planned"`},
		{name: "future plan is still a plan", entry: entry(today.AddDate(0, 0, 2), service.OutfitDayPlanned), label: ">Planned<", status: `data-status="planned"`},
		{name: "worn past day is confirmed", entry: entry(today.AddDate(0, 0, -2), service.OutfitDayWorn), label: ">Worn<", status: `data-status="worn"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayCell(pages.DayCellInput{Day: tt.entry.Day, Today: today, Entries: []service.OutfitDay{tt.entry}}))

			assert.Contains(t, html, tt.label)
			assert.Contains(t, html, tt.status)
			if tt.label != ">Not confirmed<" {
				assert.NotContains(t, html, "Not confirmed")
			}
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
		sentence string
		want     []string
		missing  []string
		wantSkip bool
	}{
		{
			name: "past plan offers log as worn and didn't wear it", day: today.AddDate(0, 0, -3), status: service.OutfitDayPlanned,
			sentence: "On Tuesday you&#39;d", want: []string{"✓ Log as worn", "Didn't wear it"}, wantSkip: true,
		},
		{
			name: "today's plan offers log as worn only", day: today, status: service.OutfitDayPlanned,
			sentence: "Today you&#39;ve", want: []string{"✓ Log as worn"}, missing: []string{"Didn't wear it"},
		},
		{
			name: "future plan offers neither", day: today.AddDate(0, 0, 3), status: service.OutfitDayPlanned,
			missing: []string{"Log as worn", "Didn't wear it"},
		},
		{
			name: "worn day is just worn", day: today.AddDate(0, 0, -3), status: service.OutfitDayWorn,
			missing: []string{"Log as worn", "Didn't wear it", "planned"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			entry := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: tt.day, OutfitName: "Office Oxford", Status: tt.status}

			html := render(t, pages.DayPane(pages.DayPaneInput{Day: tt.day, Cutoff: today, Entries: []service.OutfitDay{entry}}))

			assert.Contains(t, html, "data-day-sentence")
			assert.Contains(t, html, tt.sentence)
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.NotContains(t, html, "Mark worn", "the main outfit logs through the sentence buttons")
			skipURL := fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s"`, tt.day.Format(time.DateOnly), entry.ID)
			if tt.wantSkip {
				assert.Contains(t, html, "skipped: true")
				assert.Contains(t, html, skipURL)
			}
		})
	}
}

func TestUnitDayPaneOtherOutfitNotConfirmed(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	entry := func(day time.Time, name string, status service.OutfitDayStatus) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: name, Status: status}
	}

	tests := []struct {
		name    string
		day     time.Time
		status  service.OutfitDayStatus
		want    []string
		missing []string
	}{
		{name: "a past second plan is not confirmed", day: today.AddDate(0, 0, -3), status: service.OutfitDayPlanned, want: []string{"data-not-confirmed", ">Mark worn<", "Didn't wear it"}},
		{name: "today's second plan can be marked worn", day: today, status: service.OutfitDayPlanned, want: []string{"Planned", ">Mark worn<"}, missing: []string{"data-not-confirmed"}},
		{name: "a future second plan waits", day: today.AddDate(0, 0, 3), status: service.OutfitDayPlanned, want: []string{"Planned"}, missing: []string{"Mark worn", "data-not-confirmed"}},
		{name: "a worn second outfit is done", day: today.AddDate(0, 0, -3), status: service.OutfitDayWorn, want: []string{"Worn"}, missing: []string{"Mark worn", "data-not-confirmed"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			main := entry(tt.day, "Office Oxford", service.OutfitDayWorn)
			main.Main = true
			other := entry(tt.day, "Dinner Shirt", tt.status)

			html := render(t, pages.DayPane(pages.DayPaneInput{Day: tt.day, Cutoff: today, Entries: []service.OutfitDay{main, other}}))
			others := html[strings.Index(html, `aria-label="Other outfits on this day"`):]

			for _, s := range tt.want {
				assert.Contains(t, others, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, others, s)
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
