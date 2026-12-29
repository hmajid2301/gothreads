package handlers_test

import (
	"context"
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

	handler, svc, weather, _ := setupOutfitPlanTest(t)
	svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil)
	svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)
	weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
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
					return in.Ref.Day.Equal(day) && in.OutfitID == outfit.ID && in.Append && in.Today.Equal(todayUTC())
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

func TestUnitCreateOutfitPlanStatus(t *testing.T) {
	t.Parallel()

	today := todayUTC()

	tests := []struct {
		name string
		day  time.Time
		want service.OutfitDayStatus
	}{
		{name: "a past day is logged as worn", day: today.AddDate(0, 0, -2), want: service.OutfitDayWorn},
		{name: "today is logged as worn", day: today, want: service.OutfitDayWorn},
		{name: "tomorrow is planned", day: today.AddDate(0, 0, 1), want: service.OutfitDayPlanned},
		{name: "a later day is planned", day: today.AddDate(0, 0, 6), want: service.OutfitDayPlanned},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			outfit := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Errand"}
			handler, svc, _, planner := setupOutfitPlanTest(t)
			svc.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(outfit, nil)
			var got service.OutfitDayStatus
			planner.EXPECT().SetEntry(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.CalendarSetEntryInput) (service.OutfitDay, error) {
				got = service.OutfitDayStatusForDate(in.Ref.Day, in.Today)
				return service.OutfitDay{Day: in.Ref.Day, OutfitID: outfit.ID, Status: got}, nil
			})
			body := url.Values{"name": {"Errand"}, "item_ids": {uuid.Must(uuid.NewV7()).String()}, "planned_on": {tt.day.Format(time.DateOnly)}}.Encode()
			req := authedRequest(t, http.MethodPost, "/outfits", strings.NewReader(body), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.CreateOutfit(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitOutfitBuilderInCalendarModal(t *testing.T) {
	t.Parallel()

	day := todayUTC().AddDate(0, 0, 3)

	tests := []struct {
		name    string
		query   string
		want    []string
		notWant []string
	}{
		{
			name:    "week view gets the builder without the page around it",
			query:   fmt.Sprintf("date=%s&modal=1&view=week", day.Format(time.DateOnly)),
			want:    []string{`name="calendar_view" value="week"`, "builder-modal-close"},
			notWant: []string{"<!doctype"},
		},
		{
			name:    "month view",
			query:   fmt.Sprintf("date=%s&modal=1", day.Format(time.DateOnly)),
			want:    []string{`name="calendar_view" value="month"`},
			notWant: []string{"<!doctype"},
		},
		{
			name:    "no day keeps the full page",
			query:   "modal=1",
			want:    []string{"<!doctype"},
			notWant: []string{`name="calendar_view"`, "builder-modal-close"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, weather, _ := setupOutfitPlanTest(t)
			svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil)
			svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)
			weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/outfits/new?%s", tt.query), nil, uuid.Must(uuid.NewV7()))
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

func TestUnitCreateOutfitFromCalendarModal(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	entryID := uuid.Must(uuid.NewV7())
	future := todayUTC().AddDate(0, 0, 1)
	past := todayUTC().AddDate(0, 0, -2)

	tests := []struct {
		name        string
		day         time.Time
		view        string
		reused      bool
		planErr     error
		wantTrigger []string
		wantRefresh bool
		wantBody    []string
	}{
		{
			name: "a future day is planned and the week rings it", day: future, view: "week",
			wantTrigger: []string{fmt.Sprintf(`"builder-modal-saved":{"day":%q}`, future.Format(time.DateOnly))},
			wantRefresh: true,
			wantBody: []string{
				fmt.Sprintf("Saved Saturday to Outfits and planned it for %s", future.Format("Mon 2 Jan")),
				fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s?panel=1&amp;view=week&amp;undo=1"`, future.Format(time.DateOnly), entryID), ">Undo<",
			},
		},
		{
			name: "a past day is logged from the month grid", day: past, view: "month", wantRefresh: true,
			wantTrigger: []string{fmt.Sprintf(`"builder-modal-saved":{"day":%q}`, past.Format(time.DateOnly))},
			wantBody: []string{
				fmt.Sprintf("Saved Saturday to Outfits and logged it as worn on %s", past.Format("Mon 2 Jan")),
				fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s?panel=1&amp;undo=1"`, past.Format(time.DateOnly), entryID),
			},
		},
		{
			name: "an outfit you already had is planned instead of copied", day: future, view: "week", reused: true,
			wantTrigger: []string{`"builder-modal-saved"`},
			wantBody:    []string{fmt.Sprintf("You already had Saturday, so it&#39;s planned for %s", future.Format("Mon 2 Jan"))},
		},
		{
			name: "the outfit is kept when the day can't be saved", day: future, view: "week", planErr: assert.AnError,
			wantTrigger: []string{`"builder-modal-close":true`},
			wantBody:    []string{fmt.Sprintf("Saturday outfit created, but it couldn&#39;t be added to %s", future.Format("Mon 2 Jan"))},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			outfit := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Saturday", Reused: tt.reused}
			handler, svc, _, planner := setupOutfitPlanTest(t)
			svc.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(outfit, nil)
			planner.EXPECT().SetEntry(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.CalendarSetEntryInput) (service.OutfitDay, error) {
				return service.OutfitDay{ID: entryID, Day: in.Ref.Day, OutfitID: outfit.ID, OutfitName: outfit.Name, Status: service.OutfitDayStatusForDate(in.Ref.Day, in.Today)}, tt.planErr
			})
			body := url.Values{"name": {"Saturday"}, "item_ids": {uuid.Must(uuid.NewV7()).String()}, "planned_on": {tt.day.Format(time.DateOnly)}, "calendar_view": {tt.view}}.Encode()
			req := authedRequest(t, http.MethodPost, "/outfits", strings.NewReader(body), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.CreateOutfit(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Empty(t, w.Header().Get("HX-Redirect"))
			for _, s := range tt.wantTrigger {
				assert.Contains(t, w.Header().Get("HX-Trigger-After-Settle"), s)
			}
			if tt.wantRefresh {
				assert.JSONEq(t, `{"calendar-day-changed":true,"calendar-outfit-built":true}`, w.Header().Get("HX-Trigger"))
			}
			for _, s := range tt.wantBody {
				assert.Contains(t, w.Body.String(), s)
			}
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

func TestUnitGetOutfitWearState(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	otherID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		entries func(today time.Time) []service.OutfitDay
		listErr error
		want    string
		notWant string
	}{
		{
			name: "worn today shows the receipt",
			entries: func(today time.Time) []service.OutfitDay {
				return []service.OutfitDay{{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: outfitID, Status: service.OutfitDayWorn}}
			},
			want: "✓ Worn today", notWant: "Wear today",
		},
		{
			name: "another outfit's entries are ignored",
			entries: func(today time.Time) []service.OutfitDay {
				return []service.OutfitDay{{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: otherID, Status: service.OutfitDayWorn}}
			},
			want: "Wear today", notWant: "✓ Worn today",
		},
		{
			name: "a planned day offers move",
			entries: func(today time.Time) []service.OutfitDay {
				return []service.OutfitDay{{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, 4), OutfitID: outfitID, Status: service.OutfitDayPlanned}}
			},
			want: "Wear today instead",
		},
		{name: "calendar failure falls back to wear today", listErr: assert.AnError, want: "Wear today"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _, planner := setupOutfitPlanTest(t)
			svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "Airport"}, nil)
			svc.EXPECT().OutfitRatingState(mock.Anything, mock.Anything, outfitID).Return(service.OutfitRatingState{}, nil)
			planner.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, from, to time.Time) ([]service.OutfitDay, error) {
				assert.Equal(t, from.AddDate(0, 0, 90), to, "looks 90 days ahead")
				if tt.listErr != nil {
					return nil, tt.listErr
				}
				return tt.entries(from), nil
			})
			req := authedRequest(t, http.MethodGet, "/outfits/"+outfitID.String(), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()

			handler.GetOutfit(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Body.String(), tt.want)
			if tt.notWant != "" {
				assert.NotContains(t, w.Body.String(), tt.notWant)
			}
		})
	}
}

func TestUnitMovePlan(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	entryID := uuid.Must(uuid.NewV7())
	from := time.Date(2099, 1, 5, 0, 0, 0, 0, time.UTC)
	to := time.Date(2099, 1, 9, 0, 0, 0, 0, time.UTC)
	mine := service.OutfitDay{ID: entryID, Day: from, OutfitID: outfitID, Status: service.OutfitDayPlanned}
	validBody := fmt.Sprintf(`{"entry_id":%q,"from":"2099-01-05","date":"2099-01-09"}`, entryID)

	tests := []struct {
		name        string
		body        string
		setup       func(*mocks.MockOutfitPlanner)
		wantStatus  int
		wantTrigger string
		wantBody    string
	}{
		{
			name: "moves the plan to the new day",
			body: validBody,
			setup: func(p *mocks.MockOutfitPlanner) {
				p.EXPECT().ListRange(mock.Anything, from, from).Return([]service.OutfitDay{mine}, nil)
				p.EXPECT().ListRange(mock.Anything, to, to).Return(nil, nil)
				p.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return in.Ref.Day.Equal(to) && in.Ref.ID == uuid.Nil && in.OutfitID == outfitID && in.Append
				})).Return(service.OutfitDay{Day: to, OutfitID: outfitID, Status: service.OutfitDayPlanned}, nil)
				p.EXPECT().ClearEntry(mock.Anything, service.EntryRef{Day: from, ID: entryID}).Return(nil)
			},
			wantStatus: http.StatusOK, wantTrigger: "calendar-day-changed", wantBody: fmt.Sprintf("Moved to %s", to.Format("Mon 2 Jan")),
		},
		{
			name:       "invalid body renders form errors",
			body:       `{"entry_id":"nope","from":"2099-01-05","date":""}`,
			setup:      func(*mocks.MockOutfitPlanner) {},
			wantStatus: http.StatusBadRequest, wantBody: `role="alert"`,
		},
		{
			name:       "a past day is refused",
			body:       fmt.Sprintf(`{"entry_id":%q,"from":"2099-01-05","date":"2000-01-01"}`, entryID),
			setup:      func(*mocks.MockOutfitPlanner) {},
			wantStatus: http.StatusBadRequest, wantBody: "today or later",
		},
		{
			name: "an entry that isn't this outfit's is not found",
			body: validBody,
			setup: func(p *mocks.MockOutfitPlanner) {
				p.EXPECT().ListRange(mock.Anything, from, from).Return([]service.OutfitDay{{ID: entryID, Day: from, OutfitID: uuid.Must(uuid.NewV7())}}, nil)
			},
			wantStatus: http.StatusNotFound, wantBody: "No plan for this outfit",
		},
		{
			name: "already on the new day leaves things alone",
			body: validBody,
			setup: func(p *mocks.MockOutfitPlanner) {
				p.EXPECT().ListRange(mock.Anything, from, from).Return([]service.OutfitDay{mine}, nil)
				p.EXPECT().ListRange(mock.Anything, to, to).Return([]service.OutfitDay{{ID: uuid.Must(uuid.NewV7()), Day: to, OutfitID: outfitID}}, nil)
			},
			wantStatus: http.StatusOK, wantBody: "Already on this day",
		},
		{
			name: "saving the new day fails",
			body: validBody,
			setup: func(p *mocks.MockOutfitPlanner) {
				p.EXPECT().ListRange(mock.Anything, from, from).Return([]service.OutfitDay{mine}, nil)
				p.EXPECT().ListRange(mock.Anything, to, to).Return(nil, nil)
				p.EXPECT().SetEntry(mock.Anything, mock.Anything).Return(service.OutfitDay{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError, wantBody: "Failed to move the plan",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _, _, planner := setupOutfitPlanTest(t)
			tt.setup(planner)
			req := authedRequest(t, http.MethodPost, "/outfits/"+outfitID.String()+"/plan/move", strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()

			handler.MovePlan(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger"))
			assert.Contains(t, w.Body.String(), tt.wantBody)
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
