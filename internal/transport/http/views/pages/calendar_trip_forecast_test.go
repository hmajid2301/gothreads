package pages_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitCalendarTripForecast(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	on := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	id := uuid.Must(uuid.NewV7())
	lisbon := &service.Trip{ID: id, Settings: service.TripSettings{
		Destination: "Lisbon", Depart: on(19), Return: on(23),
		Location: &service.Location{Name: "Lisbon", Latitude: 38.72, Longitude: -9.14},
	}}

	tests := []struct {
		name   string
		in     pages.CalendarTripForecastInput
		want   []string
		absent []string
	}{
		{
			name: "no relevant trip renders nothing",
			in:   pages.CalendarTripForecastInput{Today: today},
		},
		{
			name: "trip days with a forecast link to their calendar date",
			in: pages.CalendarTripForecastInput{Trip: lisbon, Today: today, Forecast: map[string]service.Weather{
				"2026-11-19": {Code: 3, TempMax: 11},
				"2026-11-21": {Code: 0, TempMax: 24},
				"2026-11-22": {Code: 61, TempMax: 17},
				"2026-11-26": {Code: 0, TempMax: 31},
			}},
			want: []string{
				`id="calendar-trip-forecast"`, "Lisbon", "19 Nov 2026 – 23 Nov 2026", `href="/trips/` + id.String() + `"`,
				`data-trip-forecast-date="2026-11-21"`, `data-trip-forecast-date="2026-11-22"`,
				`href="/calendar?day=2026-11-21"`, `hx-get="/calendar?day=2026-11-21"`, `hx-target="#calendar-page"`, `hx-push-url="true"`,
				"☀️ 24°", "🌧️ 17°",
			},
			absent: []string{`data-trip-forecast-date="2026-11-19"`, `data-trip-forecast-date="2026-11-20"`, `data-trip-forecast-date="2026-11-23"`, "11°", "31°", "hx-swap-oob"},
		},
		{
			name: "only days inside the forecast horizon are listed",
			in: pages.CalendarTripForecastInput{
				Trip:  &service.Trip{ID: id, Settings: service.TripSettings{Destination: "Lisbon", Depart: on(30), Return: on(30).AddDate(0, 0, 10)}},
				Today: today,
				Forecast: map[string]service.Weather{
					"2026-12-05": {Code: 0, TempMax: 14},
					"2026-12-06": {Code: 61, TempMax: 12},
				},
			},
			want:   []string{`data-trip-forecast-date="2026-12-05"`, "☀️ 14°"},
			absent: []string{`data-trip-forecast-date="2026-12-06"`, "12°"},
		},
		{
			name:   "without a forecast the trip shows no temperatures",
			in:     pages.CalendarTripForecastInput{Trip: lisbon, Today: today},
			want:   []string{`id="calendar-trip-forecast"`, "Lisbon", `href="/trips/` + id.String() + `"`, "No forecast for Lisbon yet"},
			absent: []string{"°", "data-trip-forecast-date"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := render(t, pages.CalendarTripForecast(tt.in))

			if tt.in.Trip == nil {
				assert.Empty(t, got)
			}
			for _, s := range tt.want {
				assert.Contains(t, got, s)
			}
			for _, s := range tt.absent {
				assert.NotContains(t, got, s)
			}
		})
	}
}
