package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitOutfitBuilderPlan(t *testing.T) {
	t.Parallel()

	day := todayUTC().AddDate(0, 0, 3)
	far := todayUTC().AddDate(0, 0, 40)
	london := &service.Location{Name: "London", Latitude: 51.5}
	sunny := service.Weather{Code: 0, TempMin: 12, TempMax: 21, PrecipChance: 10}

	tests := []struct {
		name     string
		date     time.Time
		forecast map[string]service.Weather
		want     []string
		notWant  []string
	}{
		{
			name:     "shows the day's forecast and season",
			date:     day,
			forecast: map[string]service.Weather{day.Format(time.DateOnly): sunny},
			want: []string{
				fmt.Sprintf(`name="planned_on" value="%s"`, day.Format(time.DateOnly)),
				fmt.Sprintf("For %s", day.Format("Mon 2 Jan")),
				"Clear, 12–21°C",
				"10% rain",
				fmt.Sprintf(`value="%s" checked`, service.CurrentSeason(day, london.Latitude)),
				fmt.Sprintf(`href="/calendar?month=%s"`, day.Format("2006-01")),
				`aria-label="Back to calendar"`,
			},
			notWant: []string{`hx-get="/weather/today"`},
		},
		{
			name:     "beyond the forecast window",
			date:     far,
			forecast: map[string]service.Weather{day.Format(time.DateOnly): sunny},
			want:     []string{fmt.Sprintf("For %s", far.Format("Mon 2 Jan")), "No forecast yet"},
			notWant:  []string{"Clear, 12–21°C"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, weather, _ := setupOutfitPlanTest(t)
			svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil)
			svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)
			weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{Location: london}, nil)
			weather.EXPECT().Forecast(mock.Anything).Return(tt.forecast, nil)
			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/outfits/new?date=%s", tt.date.Format(time.DateOnly)), nil, uuid.Must(uuid.NewV7()))
			w := httptest.NewRecorder()

			handler.ShowOutfitBuilder(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitOutfitBuilderPlanIgnoresBadDates(t *testing.T) {
	t.Parallel()

	handler, svc, _, _ := setupOutfitPlanTest(t)
	svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil)
	svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)
	req := authedRequest(t, http.MethodGet, "/outfits/new?date=tomorrow", nil, uuid.Must(uuid.NewV7()))
	w := httptest.NewRecorder()

	handler.ShowOutfitBuilder(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), `name="planned_on"`)
	assert.Contains(t, w.Body.String(), `hx-get="/weather/today"`)
}

func TestUnitCreateOutfitPlansDay(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfit := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Saturday"}
	day := todayUTC().AddDate(0, 0, 5)

	tests := []struct {
		name         string
		plannedOn    string
		planErr      error
		wantRedirect string
		wantToast    string
	}{
		{
			name: "creates and plans the day", plannedOn: day.Format(time.DateOnly),
			wantRedirect: fmt.Sprintf("/calendar?month=%s", day.Format("2006-01")),
			wantToast:    fmt.Sprintf("Saturday outfit created and added to %s!", day.Format("Mon 2 Jan")),
		},
		{
			name: "outfit still saved when planning fails", plannedOn: day.Format(time.DateOnly), planErr: assert.AnError,
			wantRedirect: fmt.Sprintf("/outfits/%s", outfit.ID),
			wantToast:    fmt.Sprintf("Saturday outfit created, but it couldn&#39;t be added to %s", day.Format("Mon 2 Jan")),
		},
		{
			name: "no date keeps the plain create", wantRedirect: fmt.Sprintf("/outfits/%s", outfit.ID),
			wantToast: "Saturday outfit created!",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _, planner := setupOutfitPlanTest(t)
			svc.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(outfit, nil)
			if tt.plannedOn != "" {
				planner.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return in.Ref.Day.Equal(day) && in.OutfitID == outfit.ID && in.Append && in.Today.Equal(todayUTC().AddDate(0, 0, 1))
				})).Return(service.OutfitDay{}, tt.planErr)
			}
			body := url.Values{"name": {"Saturday"}, "item_ids": {itemID.String()}, "planned_on": {tt.plannedOn}}.Encode()
			req := authedRequest(t, http.MethodPost, "/outfits", strings.NewReader(body), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.CreateOutfit(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			assert.Contains(t, w.Body.String(), tt.wantToast)
		})
	}
}

func TestUnitSuggestOutfitForPlannedDay(t *testing.T) {
	t.Parallel()

	day := todayUTC().AddDate(0, 0, 2)
	far := todayUTC().AddDate(0, 0, 30)
	london := &service.Location{Name: "London", Latitude: 51.5}
	rain := service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 80}

	tests := []struct {
		name        string
		date        time.Time
		wantWeather string
	}{
		{name: "uses the day's forecast", date: day, wantWeather: fmt.Sprintf("London on %s: %s", day.Format("Mon 2 Jan"), rain.Summary())},
		{name: "says when there is no forecast yet", date: far, wantWeather: fmt.Sprintf("No forecast yet for London on %s", far.Format("Mon 2 Jan"))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, weather, _ := setupOutfitPlanTest(t)
			userID := uuid.Must(uuid.NewV7())
			weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{Location: london}, nil)
			weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{day.Format(time.DateOnly): rain}, nil)
			svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, userID, mock.MatchedBy(func(req service.SuggestOutfitRequest) bool {
				return req.Weather == tt.wantWeather && req.Season == service.CurrentSeason(tt.date, london.Latitude)
			})).Return(uuid.Must(uuid.NewV7()), nil)
			body := url.Values{"planned_on": {tt.date.Format(time.DateOnly)}}.Encode()
			req := authedRequest(t, http.MethodPost, "/outfits/suggest", strings.NewReader(body), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.SuggestOutfit(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
		})
	}
}

func setupOutfitPlanTest(t *testing.T) (*handlers.OutfitHandler, *mocks.MockOutfitService, *mocks.MockBuilderWeather, *mocks.MockOutfitPlanner) {
	t.Helper()
	svc := mocks.NewMockOutfitService(t)
	weather := mocks.NewMockBuilderWeather(t)
	planner := mocks.NewMockOutfitPlanner(t)
	handler := handlers.NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc).WithWeather(weather).WithPlanner(planner)
	return handler, svc, weather, planner
}
