package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitCalendarComingUp(t *testing.T) {
	t.Parallel()

	today := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	thisWeek := WeekGrid(today)
	trip := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "Manchester", Depart: today.AddDate(0, 0, -2), Return: today.AddDate(0, 0, 4)}
	planned := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, 2), OutfitName: "Lusekofte & Chambray", Status: service.OutfitDayPlanned, Main: true}
	forecast := map[string]service.Weather{today.AddDate(0, 0, 2).Format(time.DateOnly): {Code: 3, TempMax: 4}}

	tests := []struct {
		name    string
		in      CalendarComingUpInput
		want    []string
		missing []string
	}{
		{
			name: "starts the day after the week and groups the trip",
			in:   CalendarComingUpInput{Today: today, Week: thisWeek, Days: []service.OutfitDay{planned}, Trips: []service.TripSpan{trip}, Forecast: forecast},
			want: []string{
				`data-coming-up-date="2027-01-04"`, `data-coming-up-date="2027-01-09"`, "✈ Manchester · to 6 Jan", "After that",
				"Lusekofte &amp; Chambray", "☁️ 4°", `data-status="planned"`, `id="coming-up-pick-2027-01-05"`,
			},
			missing: []string{`data-coming-up-date="2027-01-03"`, `data-coming-up-date="2027-01-10"`},
		},
		{
			name:    "a past week starts from today",
			in:      CalendarComingUpInput{Today: today, Week: WeekGrid(today.AddDate(0, 0, -14))},
			want:    []string{`data-coming-up-date="2027-01-02"`, `data-coming-up-date="2027-01-07"`},
			missing: []string{"After that", "✈"},
		},
		{
			name: "weeks past the forecast have nothing coming up",
			in:   CalendarComingUpInput{Today: today, Week: WeekGrid(today.AddDate(0, 0, 21))},
			want: []string{`id="calendar-coming-up"`, "hidden"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf strings.Builder
			require.NoError(t, CalendarComingUp(tt.in).Render(t.Context(), &buf))
			html := buf.String()

			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
			for _, missing := range tt.missing {
				assert.NotContains(t, html, missing)
			}
		})
	}
}
