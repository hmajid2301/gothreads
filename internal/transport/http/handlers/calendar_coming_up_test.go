package handlers_test

import (
	"io"
	"log/slog"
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
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_ComingUp(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	horizon := today.AddDate(0, 0, service.ForecastDays-1)
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	lisbon := &service.Location{Name: "Lisbon", Latitude: 38.72, Longitude: -9.14}
	tripID := uuid.Must(uuid.NewV7())
	span := service.TripSpan{ID: tripID, Destination: "Lisbon", Depart: on(11, 23), Return: on(11, 25)}
	trip := func(loc *service.Location) *service.Trip {
		return &service.Trip{ID: tripID, Settings: service.TripSettings{Destination: "Lisbon", Depart: span.Depart, Return: span.Return, Location: loc}}
	}
	home := map[string]service.Weather{"2026-11-23": {Code: 3, TempMax: 11}, "2026-11-26": {Code: 3, TempMax: 9}}
	destination := map[string]service.Weather{"2026-11-23": {Code: 0, TempMax: 24}, "2026-11-24": {Code: 61, TempMax: 17}}
	office := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: on(11, 26), OutfitName: "Office Fit", Status: service.OutfitDayPlanned, Main: true}

	tests := []struct {
		name        string
		path        string
		coverage    []service.OutfitDay
		coverageErr error
		forecastErr error
		spans       []service.TripSpan
		trip        *service.Trip
		getErr      error
		destination bool
		want        []string
		absent      []string
	}{
		{
			name:     "lists the six days after the shown week with their outfits",
			path:     "/calendar",
			coverage: []service.OutfitDay{office},
			want: []string{
				`data-coming-up-date="2026-11-23"`, `data-coming-up-date="2026-11-28"`, "Office Fit", `href="/calendar?day=2026-11-26"`,
				`id="coming-up-pick-2026-11-23"`, "data-plan-ahead-open", "☁️ 9°",
			},
			absent: []string{`data-coming-up-date="2026-11-22"`, `data-coming-up-date="2026-11-29"`, `id="coming-up-pick-2026-11-26"`, "After that"},
		},
		{
			name:   "a browsed past week starts from today",
			path:   "/calendar?date=2026-10-07",
			want:   []string{`data-coming-up-date="2026-11-20"`, `data-coming-up-date="2026-11-25"`},
			absent: []string{`data-coming-up-date="2026-11-19"`, `data-coming-up-date="2026-11-26"`},
		},
		{
			name:        "failing to list upcoming days hides the card",
			path:        "/calendar",
			coverageErr: assert.AnError,
			want:        []string{"md:p-5 hidden"},
		},
		{
			name:        "a forecast error still lists the days",
			path:        "/calendar",
			forecastErr: assert.AnError,
			want:        []string{`data-coming-up-date="2026-11-23"`},
			absent:      []string{"°"},
		},
		{
			name:        "trip days are grouped under the trip with the destination's weather",
			path:        "/calendar",
			spans:       []service.TripSpan{span},
			trip:        trip(lisbon),
			destination: true,
			want: []string{
				"✈ Lisbon · to 25 Nov", `href="/trips/` + tripID.String() + `"`, "☀️ 24°", "🌧️ 17°", "After that", "☁️ 9°",
			},
			absent: []string{"11°"},
		},
		{
			name:   "a destination without coordinates keeps home's weather",
			path:   "/calendar",
			spans:  []service.TripSpan{span},
			trip:   trip(nil),
			want:   []string{"✈ Lisbon · to 25 Nov", "☁️ 11°"},
			absent: []string{"24°"},
		},
		{
			name:   "a trip that cannot be loaded keeps home's weather",
			path:   "/calendar",
			spans:  []service.TripSpan{span},
			getErr: assert.AnError,
			want:   []string{"✈ Lisbon · to 25 Nov", "☁️ 11°"},
		},
		{
			name:   "a trip past the forecast horizon is not loaded",
			path:   "/calendar",
			spans:  []service.TripSpan{{ID: tripID, Destination: "Lisbon", Depart: horizon.AddDate(0, 0, 1), Return: horizon.AddDate(0, 0, 3)}},
			want:   []string{"☁️ 11°"},
			absent: []string{"✈ Lisbon"},
		},
		{
			name: "the summary refreshes coming up out of band within its week",
			path: "/calendar/summary?date=2026-11-20&day=2026-11-20",
			want: []string{
				`hx-swap-oob="outerHTML:#calendar-page[data-calendar-week=&#39;2026-11-16&#39;] #calendar-coming-up"`, `data-coming-up-date="2026-11-23"`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, cal, outfits, weather, trips := setupComingUpTest(t)
			cal.EXPECT().ListRange(mock.Anything, today, horizon).Return(tt.coverage, tt.coverageErr).Once()
			cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().WeekTries(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			forecast := home
			if tt.forecastErr != nil {
				forecast = nil
			}
			weather.EXPECT().Forecast(mock.Anything).Return(forecast, tt.forecastErr).Maybe()
			trips.EXPECT().Spans(mock.Anything, userID, today, horizon).Return(tt.spans, nil).Once()
			trips.EXPECT().Spans(mock.Anything, userID, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			if tt.trip != nil || tt.getErr != nil {
				got := service.Trip{}
				if tt.trip != nil {
					got = *tt.trip
				}
				trips.EXPECT().Get(mock.Anything, userID, tripID).Return(got, tt.getErr).Once()
			}
			if tt.destination {
				weather.EXPECT().ForecastAt(mock.Anything, lisbon.Latitude, lisbon.Longitude).Return(destination, nil).Once()
			}

			req := authedRequest(t, http.MethodGet, tt.path, nil, userID)
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))
			w := httptest.NewRecorder()
			if strings.HasPrefix(tt.path, "/calendar/summary") {
				handler.ShowSummary(w, req)
			} else {
				handler.ShowCalendar(w, req)
			}

			assert.Equal(t, http.StatusOK, w.Code)
			card := comingUpMarkup(t, w.Body.String())
			for _, s := range tt.want {
				assert.Contains(t, card, s)
			}
			for _, s := range tt.absent {
				assert.NotContains(t, card, s)
			}
		})
	}
}

func setupComingUpTest(t *testing.T) (*handlers.CalendarHandler, *mocks.MockCalendarService, *mocks.MockOutfitService, *mocks.MockCalendarForecaster, *mocks.MockCalendarTrips) {
	t.Helper()

	cal := mocks.NewMockCalendarService(t)
	outfits := mocks.NewMockOutfitService(t)
	weather := mocks.NewMockCalendarForecaster(t)
	trips := mocks.NewMockCalendarTrips(t)
	handler := handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Calendar: cal, Outfits: outfits, Weather: weather,
		Occasions: mocks.NewMockCalendarOccasions(t), Trips: trips, Validate: httptransport.NewRequestValidator(),
	})
	return handler, cal, outfits, weather, trips
}

func comingUpMarkup(t *testing.T, body string) string {
	t.Helper()

	start := strings.Index(body, `id="calendar-coming-up"`)
	if start < 0 {
		t.Fatalf("no #calendar-coming-up in %s", body)
	}
	start = strings.LastIndex(body[:start], "<")
	end := strings.Index(body[start:], "</section>")
	if end < 0 {
		t.Fatal("unterminated #calendar-coming-up")
	}
	return body[start : start+end]
}
