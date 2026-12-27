package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitInsightsYearWeather(t *testing.T) {
	t.Parallel()

	jan12 := time.Date(2026, time.January, 12, 0, 0, 0, 0, time.UTC)
	road := &service.YearRoad{Trips: []service.YearTrip{{Span: service.TripSpan{Destination: "Lisbon", Depart: jan12}}}}
	goodbyes := &service.YearGoodbyes{Count: 1, Items: []service.Item{{Name: "Old Runners", Archived: true}}}
	weather := func(units service.Units, median, coldest float64, assumed bool) *service.YearWeather {
		return &service.YearWeather{
			Units: units, Logged: 57, Covered: 42, MedianHighC: median, Wet: 8, Assumed: assumed,
			Coldest: service.RecordedWeather{Day: jan12, TempMinC: coldest, TempMaxC: 2},
		}
	}

	tests := []struct {
		name    string
		in      service.YearReview
		want    []string
		notWant []string
		rail    int
	}{
		{
			name: "metric chapter sits between the road and goodbyes",
			in: service.YearReview{
				Year: 2026, Days: &service.YearDays{Logged: 57}, Road: road, Weather: weather(service.UnitsMetric, 9.4, -4.2, true), Goodbyes: goodbyes,
			},
			want: []string{
				"4 chapters", "02 · On the road", "03 · Your weather", "04 · Goodbyes", `href="#weather"`, `id="weather"`, `x-ref="weather"`,
				"bg-info text-ink", "You’re a 9° man.", "9°C was the median daily high on days you logged a wear.",
				"Weather for 42 of 57 logged days.", "Coldest logged day", "−4°C · 12 Jan", "Wet days", "8 of 42",
				"At least 1 mm of precipitation.", "Weather data: Open-Meteo", "Daily model estimates; not temperatures at the time you wore something.",
				"Some past days use your saved home location.",
			},
			notWant: []string{"Daily model estimates; temperatures rounded for display."},
			rail:    4,
		},
		{
			name: "imperial units convert at render and negative zero is plain zero",
			in:   service.YearReview{Year: 2026, Days: &service.YearDays{Logged: 57}, Weather: weather(service.UnitsImperial, -17.9, -17.6, false)},
			want: []string{"You’re a 0° man.", "0°F was the median daily high", "0°F · 12 Jan", "02 · Your weather"},
			notWant: []string{"−0", "°C", "saved home location"},
			rail:    2,
		},
		{
			name:    "no weather, no chapter",
			in:      service.YearReview{Year: 2026, Days: &service.YearDays{Logged: 57}, Road: road, Goodbyes: goodbyes},
			want:    []string{"3 chapters", "03 · Goodbyes"},
			notWant: []string{"Your weather", `href="#weather"`, "Open-Meteo"},
			rail:    3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.InsightsYear(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, tt.rail*2, strings.Count(html, `:aria-current="current === `))
		})
	}
}
