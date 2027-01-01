package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/clock"
	"gothreads/internal/service"
)

func TestUnitCalendarHandler_TripForecast(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	lisbon := &service.Location{Name: "Lisbon", Latitude: 38.72, Longitude: -9.14}
	past, upcoming := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	pastSpan := service.TripSpan{ID: past, Destination: "Porto", Depart: on(11, 16), Return: on(11, 18)}
	upcomingSpan := service.TripSpan{ID: upcoming, Destination: "Lisbon", Depart: on(11, 21), Return: on(11, 24)}
	trip := func(loc *service.Location) *service.Trip {
		return &service.Trip{ID: upcoming, Settings: service.TripSettings{Destination: "Lisbon", Depart: on(11, 21), Return: on(11, 24), Location: loc}}
	}
	destination := map[string]service.Weather{"2026-11-20": {Code: 0, TempMax: 31}, "2026-11-21": {Code: 0, TempMax: 24}, "2026-11-22": {Code: 61, TempMax: 17}}
	home := map[string]service.Weather{"2026-11-21": {Code: 3, TempMax: 9}}

	tests := []struct {
		name        string
		path        string
		week        [2]time.Time
		weekSpans   []service.TripSpan
		spans       []service.TripSpan
		trip        *service.Trip
		getErr      error
		forecast    bool
		forecastErr error
		want        []string
		absent      []string
	}{
		{
			name:     "the first upcoming trip shows its destination forecast",
			path:     "/calendar",
			week:     [2]time.Time{on(11, 16), on(11, 22)},
			spans:    []service.TripSpan{pastSpan, upcomingSpan},
			trip:     trip(lisbon),
			forecast: true,
			want: []string{
				"Lisbon", `href="/trips/` + upcoming.String() + `"`, `href="/calendar?day=2026-11-21"`, `hx-target="#calendar-page"`,
				"☀️ 24°", "🌧️ 17°",
			},
			absent: []string{"Porto", "9°", "31°"},
		},
		{
			name:   "a destination without coordinates shows the trip without temperatures",
			path:   "/calendar",
			week:   [2]time.Time{on(11, 16), on(11, 22)},
			spans:  []service.TripSpan{upcomingSpan},
			trip:   trip(nil),
			want:   []string{"Lisbon", `href="/trips/` + upcoming.String() + `"`, "No forecast for Lisbon yet"},
			absent: []string{"°"},
		},
		{
			name:        "a forecast error shows the trip without temperatures",
			path:        "/calendar",
			week:        [2]time.Time{on(11, 16), on(11, 22)},
			spans:       []service.TripSpan{upcomingSpan},
			trip:        trip(lisbon),
			forecast:    true,
			forecastErr: assert.AnError,
			want:        []string{"Lisbon", `href="/trips/` + upcoming.String() + `"`, "No forecast for Lisbon yet"},
			absent:      []string{"°"},
		},
		{
			name:     "a past browsed week still shows the upcoming trip",
			path:     "/calendar?date=2026-11-04",
			week:     [2]time.Time{on(11, 2), on(11, 8)},
			spans:    []service.TripSpan{upcomingSpan},
			trip:     trip(lisbon),
			forecast: true,
			want:     []string{"Lisbon", `href="/trips/` + upcoming.String() + `"`, "☀️ 24°"},
		},
		{
			name:      "a browsed week trip beyond the forecast horizon has no card",
			path:      "/calendar?date=2026-12-16",
			week:      [2]time.Time{on(12, 14), on(12, 20)},
			weekSpans: []service.TripSpan{{ID: upcoming, Destination: "Lisbon", Depart: on(12, 15), Return: on(12, 18)}},
		},
		{
			name:     "a trip departing on the last forecast day has a card",
			path:     "/calendar?date=2026-12-05",
			week:     [2]time.Time{on(11, 30), on(12, 6)},
			spans:    []service.TripSpan{{ID: upcoming, Destination: "Lisbon", Depart: on(12, 5), Return: on(12, 7)}},
			trip:     &service.Trip{ID: upcoming, Settings: service.TripSettings{Destination: "Lisbon", Depart: on(12, 5), Return: on(12, 7), Location: lisbon}},
			forecast: true,
			want:     []string{"Lisbon", `href="/trips/` + upcoming.String() + `"`},
		},
		{
			name:  "a trip departing the day after the forecast horizon has no card",
			path:  "/calendar?date=2026-12-06",
			week:  [2]time.Time{on(11, 30), on(12, 6)},
			spans: []service.TripSpan{{ID: upcoming, Destination: "Lisbon", Depart: on(12, 6), Return: on(12, 8)}},
		},
		{
			name:      "a trip that already ended has no card",
			path:      "/calendar",
			week:      [2]time.Time{on(11, 16), on(11, 22)},
			weekSpans: []service.TripSpan{pastSpan},
		},
		{
			name:   "a trip that cannot be loaded has no card",
			path:   "/calendar",
			week:   [2]time.Time{on(11, 16), on(11, 22)},
			spans:  []service.TripSpan{upcomingSpan},
			getErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, cal, outfits, weather, trips := setupPlanAheadTest(t)
			cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().WeekTries(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			weather.EXPECT().Forecast(mock.Anything).Return(home, nil).Maybe()
			trips.EXPECT().Spans(mock.Anything, userID, tt.week[0], tt.week[1]).Return(tt.weekSpans, nil).Once()
			trips.EXPECT().Spans(mock.Anything, userID, today, today.AddDate(0, 0, service.ForecastDays-1)).Return(tt.spans, nil).Once()
			if tt.trip != nil || tt.getErr != nil {
				got := service.Trip{}
				if tt.trip != nil {
					got = *tt.trip
				}
				trips.EXPECT().Get(mock.Anything, userID, upcoming).Return(got, tt.getErr).Once()
			}
			if tt.forecast {
				weather.EXPECT().ForecastAt(mock.Anything, 38.72, -9.14).Return(destination, tt.forecastErr).Once()
			}

			req := authedRequest(t, http.MethodGet, tt.path, nil, userID)
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))
			w := httptest.NewRecorder()
			handler.ShowCalendar(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			if len(tt.want) == 0 {
				assert.NotContains(t, body, `id="calendar-trip-forecast"`)
				return
			}
			card := tripForecastMarkup(t, body)
			for _, s := range tt.want {
				assert.Contains(t, card, s)
			}
			for _, s := range tt.absent {
				assert.NotContains(t, card, s)
			}
		})
	}
}

func tripForecastMarkup(t *testing.T, body string) string {
	t.Helper()

	start := strings.Index(body, `id="calendar-trip-forecast"`)
	if start < 0 {
		t.Fatalf("no #calendar-trip-forecast in %s", body)
	}
	start = strings.LastIndex(body[:start], "<")
	end := strings.Index(body[start:], "</section>")
	if end < 0 {
		t.Fatal("unterminated #calendar-trip-forecast")
	}
	return body[start : start+end]
}
