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
