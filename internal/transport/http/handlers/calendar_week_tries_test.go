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

func TestUnitCalendarHandler_WeekTries(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	monday, sunday := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	saturday := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	airport := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Airport Comfy", Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Grey Cardigan", Category: "Outerwear"}}}
	sundayBefore := service.OutfitDay{Day: monday.AddDate(0, 0, -1), OutfitName: "Cosy Sunday", Status: service.OutfitDayWorn}
	planned := func(day time.Time) service.OutfitDay {
		return service.OutfitDay{Day: day, OutfitName: "Planned", Status: service.OutfitDayPlanned}
	}
	everyDay := func(except ...time.Time) []service.OutfitDay {
		var days []service.OutfitDay
		for d := monday; !d.After(sunday); d = d.AddDate(0, 0, 1) {
			if !containsDate(except, d) {
				days = append(days, planned(d))
			}
		}
		return days
	}

	tests := []struct {
		name      string
		week      []service.OutfitDay
		wantTries bool
		want      []string
		missing   []string
	}{
		{
			name:      "free days ahead show a try with plan it",
			week:      everyDay(saturday),
			wantTries: true,
			want: []string{
				"data-try", ">Try</span>", "Airport Comfy", "Last worn 63 days ago", `hx-post="/calendar/entries?view=week"`,
				`:hx-vals="JSON.stringify({ date: &#34;2027-01-02&#34;, outfit_ids: [&#34;` + airport.ID.String() + `&#34;], today })"`,
				`aria-label="Plan Airport Comfy for Saturday 2 January"`, ">Plan it</button>",
				`hx-trigger="calendar-days-filled from:body, calendar-day-changed from:body, calendar-selection-reconcile[detail.week] from:body"`,
			},
		},
		{
			name:    "a fully planned week asks for no tries",
			week:    everyDay(),
			missing: []string{"data-try", "Plan it"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			cal.EXPECT().ListRange(mock.Anything, monday, sunday).Return(tt.week, nil)
			cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			cal.EXPECT().ListRange(mock.Anything, today, today.AddDate(0, 0, 15)).Return(tt.week, nil)
			if tt.wantTries {
				cal.EXPECT().ListRange(mock.Anything, sundayBefore.Day, sundayBefore.Day).Return([]service.OutfitDay{sundayBefore}, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
				outfits.EXPECT().WeekTries(mock.Anything, mock.MatchedBy(func(in service.WeekTriesInput) bool {
					return len(in.Days) == 7 && in.Days[0].Equal(monday) && in.Today.Equal(today) && len(in.Entries) == 7 && in.Entries[0].OutfitName == "Cosy Sunday"
				})).Return(map[string]service.OutfitSuggestion{"2027-01-02": {Outfit: airport, Reason: "Last worn 63 days ago"}}, nil)
			} else {
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
			}

			req := authedRequest(t, http.MethodGet, "/calendar?date=2026-12-29", nil, uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))
			w := httptest.NewRecorder()
			handler.ShowCalendar(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
			planAhead := planAheadMarkup(t, w.Body.String())
			assert.Equal(t, tt.wantTries, strings.Contains(planAhead, "data-plan-ahead-try"))
		})
	}
}

func TestUnitCalendarHandler_PlanAhead(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	window := today.AddDate(0, 0, service.ForecastDays-1)
	on := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	airport := service.OutfitSuggestion{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Airport Comfy"}, Reason: "Last worn 63 days ago"}
	covered := service.OutfitSuggestion{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Covered Day"}}
	trip := uuid.Must(uuid.NewV7())

	tests := []struct {
		name        string
		path        string
		coverage    []service.OutfitDay
		coverageErr error
		forecastErr error
		tries       map[string]service.OutfitSuggestion
		trips       []service.TripSpan
		want        []string
		absent      []string
	}{
		{
			name:     "a browsed past week still offers dates from today",
			path:     "/calendar?date=2026-10-07",
			coverage: []service.OutfitDay{{Day: on(20), Status: service.OutfitDayWorn}, {Day: on(22), Status: service.OutfitDayPlanned}},
			want:     []string{`data-plan-ahead-date="2026-11-21"`, `data-plan-ahead-date="2026-11-23"`, `data-plan-ahead-date="2026-11-24"`, `href="/calendar?day=2026-11-21"`},
			absent:   []string{`data-plan-ahead-date="2026-11-20"`, `data-plan-ahead-date="2026-11-22"`, "data-plan-ahead-try"},
		},
		{
			name:        "no weather still offers dates with only exact-date tries",
			path:        "/calendar",
			coverage:    []service.OutfitDay{{Day: on(22), Status: service.OutfitDayPlanned}},
			forecastErr: assert.AnError,
			tries:       map[string]service.OutfitSuggestion{"2026-11-21": airport, "2026-11-22": covered},
			want:        []string{`data-plan-ahead-date="2026-11-20"`, `data-plan-ahead-date="2026-11-21"`, `data-plan-ahead-date="2026-11-23"`, "Airport Comfy", "Last worn 63 days ago"},
			absent:      []string{"Covered Day", `data-plan-ahead-date="2026-11-22"`},
		},
		{
			name:        "failing to list coverage omits the content instead of offering every date",
			path:        "/calendar",
			coverageErr: assert.AnError,
			tries:       map[string]service.OutfitSuggestion{},
			want:        []string{"hidden"},
			absent:      []string{"data-plan-ahead-date", "Plan ahead"},
		},
		{
			name:  "a date on a trip links to that trip",
			path:  "/calendar?date=2026-10-07",
			trips: []service.TripSpan{{ID: trip, Destination: "Lisbon", Depart: on(21), Return: on(24)}},
			want:  []string{`href="/trips/` + trip.String() + `"`, "✈ Lisbon"},
		},
		{
			name:     "the summary refreshes plan ahead out of band within its week",
			path:     "/calendar/summary?date=2026-11-20&day=2026-11-20",
			coverage: []service.OutfitDay{{Day: on(20), Status: service.OutfitDayPlanned}},
			tries:    map[string]service.OutfitSuggestion{"2026-11-21": airport},
			want: []string{
				`hx-swap-oob="outerHTML:#calendar-page[data-calendar-week=&#39;2026-11-16&#39;] #calendar-plan-ahead"`,
				`data-plan-ahead-date="2026-11-21"`, "Airport Comfy",
			},
			absent: []string{`data-plan-ahead-date="2026-11-20"`},
		},
		{
			name:   "the summary for a past week asks for no week tries",
			path:   "/calendar/summary?date=2026-10-07&day=2026-10-07",
			want:   []string{`hx-swap-oob="outerHTML:#calendar-page[data-calendar-week=&#39;2026-10-05&#39;] #calendar-plan-ahead"`, `data-plan-ahead-date="2026-11-20"`},
			absent: []string{"data-plan-ahead-try"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, cal, outfits, weather, trips := setupPlanAheadTest(t)
			cal.EXPECT().ListRange(mock.Anything, today, window).Return(tt.coverage, tt.coverageErr).Once()
			cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			weather.EXPECT().Forecast(mock.Anything).Return(nil, tt.forecastErr).Maybe()
			if tt.tries != nil {
				outfits.EXPECT().WeekTries(mock.Anything, mock.Anything).Return(tt.tries, nil).Once()
			}
			trips.EXPECT().Spans(mock.Anything, userID, today, window).Return(tt.trips, nil).Once()
			trips.EXPECT().Spans(mock.Anything, userID, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			trips.EXPECT().Get(mock.Anything, userID, mock.Anything).Return(service.Trip{}, assert.AnError).Maybe()

			req := authedRequest(t, http.MethodGet, tt.path, nil, userID)
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))
			w := httptest.NewRecorder()
			if strings.HasPrefix(tt.path, "/calendar/summary") {
				handler.ShowSummary(w, req)
			} else {
				handler.ShowCalendar(w, req)
			}

			assert.Equal(t, http.StatusOK, w.Code)
			planAhead := planAheadMarkup(t, w.Body.String())
			for _, s := range tt.want {
				assert.Contains(t, planAhead, s)
			}
			for _, s := range tt.absent {
				assert.NotContains(t, planAhead, s)
			}
		})
	}
}

func setupPlanAheadTest(t *testing.T) (*handlers.CalendarHandler, *mocks.MockCalendarService, *mocks.MockOutfitService, *mocks.MockCalendarForecaster, *mocks.MockCalendarTrips) {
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

func planAheadMarkup(t *testing.T, body string) string {
	t.Helper()

	start := strings.Index(body, `id="calendar-plan-ahead"`)
	if start < 0 {
		t.Fatalf("no #calendar-plan-ahead in %s", body)
	}
	start = strings.LastIndex(body[:start], "<")
	end := strings.Index(body[start:], "</section>")
	if end < 0 {
		t.Fatal("unterminated #calendar-plan-ahead")
	}
	return body[start : start+end]
}

func containsDate(days []time.Time, day time.Time) bool {
	for _, d := range days {
		if d.Equal(day) {
			return true
		}
	}
	return false
}
