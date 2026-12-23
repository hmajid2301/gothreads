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
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_ShowCalendar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		query      string
		setupMock  func(*mocks.MockCalendarService)
		wantStatus int
		wantInBody []string
	}{
		{
			name:  "renders requested month with outfit days",
			query: "?month=2026-11",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return([]service.OutfitDay{
					{Day: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), OutfitName: "Office Fit"},
					{Day: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), OutfitName: "Spillover Fit"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				"November 2026", "Office Fit", "Spillover Fit", `id="day-2026-11-03"`, "/calendar?month=2026-10", "/calendar?month=2026-12",
				`href="/calendar?view=week&amp;date=2026-11-01"`, `href="/calendar?month=2026-11" aria-current="page"`,
				`hx-get="/calendar/forecast?from=2026-10-26&amp;to=2026-12-06"`, "min-h-16",
			},
		},
		{
			name:  "renders the week containing date",
			query: "?view=week&date=2026-12-31",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)).Return([]service.OutfitDay{
					{Day: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC), OutfitName: "New Year Fit"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				"28 December 2026 – 3 January 2027", "New Year Fit", `id="day-2027-01-03"`,
				`href="/calendar?view=week&amp;date=2026-12-21"`, `href="/calendar?view=week&amp;date=2027-01-04"`,
				`aria-label="Previous week"`, `href="/calendar?month=2026-12"`, `href="/calendar?view=week&amp;date=2026-12-31" aria-current="page"`,
				`hx-get="/calendar/forecast?from=2026-12-28&amp;to=2027-01-03"`, `hx-get="/calendar/days/2026-12-28/edit?view=week"`, "min-h-16", `id="calendar-grid"`,
			},
		},
		{name: "invalid week date", query: "?view=week&date=nope", wantStatus: http.StatusBadRequest},
		{name: "invalid month", query: "?month=nope", wantStatus: http.StatusBadRequest},
		{
			name:  "service error",
			query: "?month=2026-11",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _ := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}

			w := httptest.NewRecorder()
			handler.ShowCalendar(w, authedRequest(t, http.MethodGet, "/calendar"+tt.query, nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_InvalidEntryID(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, entry := range []string{"not-an-id", uuid.Nil.String()} {
		t.Run(entry, func(t *testing.T) {
			handler, cal, _, _ := setupCalendarTest(t)
			outfit := uuid.Must(uuid.NewV7())
			cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, outfit).
				Return(service.OutfitDay{Day: day, OutfitID: outfit}, nil).Maybe()
			req := authedRequest(t, http.MethodPut, "/calendar/days/2026-12-01/entries", strings.NewReader(fmt.Sprintf(`{"outfit_id":%q}`, outfit)), uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-01")
			req.SetPathValue("entry", entry)
			w := httptest.NewRecorder()

			handler.SetDay(w, req)

			assert.Equal(t, http.StatusBadRequest, w.Code)
		})
	}
}

func TestUnitCalendarHandler_EntryWrites(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	future := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	entryA, entryB := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	body := fmt.Sprintf(`{"outfit_id":%q,"label":"  Gym  "}`, outfitID)
	two := []service.OutfitDay{
		{ID: entryA, Day: day, OutfitID: outfitID, OutfitName: "Work", Status: service.OutfitDayWorn},
		{ID: entryB, Day: day, OutfitID: outfitID, OutfitName: "Gym", Status: service.OutfitDayWorn},
	}

	tests := []struct {
		name       string
		method     string
		date       string
		entry      string
		body       string
		call       func(*handlers.CalendarHandler, http.ResponseWriter, *http.Request)
		setupMock  func(*mocks.MockCalendarService)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:   "append to a day that already has an outfit",
			method: http.MethodPost, date: "2026-12-01", body: body,
			call: (*handlers.CalendarHandler).SetDay,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return in.Append && in.Ref == service.EntryRef{Day: day} && in.OutfitID == outfitID && in.Label != nil && *in.Label == "Gym"
				})).Return(two[1], nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return(two, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="day-2026-12-01"`, `id="day-editor" hx-swap-oob="innerHTML"`, "Outfits for this day", "Editing Gym"},
		},
		{
			name:   "swap a specific entry",
			method: http.MethodPut, date: "2026-12-01", entry: entryA.String(), body: body,
			call: (*handlers.CalendarHandler).SetDay,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return !in.Append && in.Ref == service.EntryRef{Day: day, ID: entryA} && in.OutfitID == outfitID
				})).Return(two[0], nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return(two, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Editing Work", fmt.Sprintf(`hx-put="/calendar/days/2026-12-01/entries/%s"`, entryA)},
		},
		{
			name:   "entry from another day or user is not found",
			method: http.MethodPut, date: "2026-12-01", entry: entryB.String(), body: body,
			call: (*handlers.CalendarHandler).SetDay,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetEntry(mock.Anything, mock.Anything).Return(service.OutfitDay{}, service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Outfit not found"},
			notInBody:  []string{"day-editor"},
		},
		{
			name:   "confirm a past planned entry",
			method: http.MethodPost, date: "2026-12-01", entry: entryA.String(),
			call: (*handlers.CalendarHandler).ConfirmDay,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ConfirmEntry(mock.Anything, mock.MatchedBy(func(in service.ConfirmEntryInput) bool {
					return in.Ref == service.EntryRef{Day: day, ID: entryA}
				})).Return(two[0], nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return(two, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Logged Work as worn", "Editing Work"},
		},
		{
			name:   "confirming a future entry is rejected",
			method: http.MethodPost, date: "2030-01-01", entry: entryA.String(),
			call: (*handlers.CalendarHandler).ConfirmDay,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ConfirmEntry(mock.Anything, mock.MatchedBy(func(in service.ConfirmEntryInput) bool {
					return in.Ref == service.EntryRef{Day: future, ID: entryA}
				})).Return(service.OutfitDay{}, service.ErrFutureDay)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"future day"},
		},
		{
			name:   "clear one entry keeps the drawer open",
			method: http.MethodDelete, date: "2026-12-01", entry: entryB.String(),
			call: (*handlers.CalendarHandler).ClearDay,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearEntry(mock.Anything, service.EntryRef{Day: day, ID: entryB}).Return(nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return(two[:1], nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Outfit removed", `id="day-editor" hx-swap-oob="innerHTML"`},
		},
		{
			name:   "clearing a missing entry is not found",
			method: http.MethodDelete, date: "2026-12-01", entry: entryB.String(),
			call: (*handlers.CalendarHandler).ClearDay,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearEntry(mock.Anything, service.EntryRef{Day: day, ID: entryB}).Return(service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No outfit on this day"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, _ := setupCalendarTest(t)
			tt.setupMock(cal)
			outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: outfitID, Name: "Work"}}, nil).Maybe()
			outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().SuggestForDay(mock.Anything, mock.Anything, mock.Anything, 3).Return(nil, nil).Maybe()

			req := authedRequest(t, tt.method, fmt.Sprintf("/calendar/days/%s/entries/%s", tt.date, tt.entry), strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", tt.date)
			req.SetPathValue("entry", tt.entry)
			w := httptest.NewRecorder()

			tt.call(handler, w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_SetDay(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		date       string
		body       string
		setupMock  func(*mocks.MockCalendarService)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name: "logs outfit for day",
			date: "2026-12-01",
			body: `{"outfit_id":"` + outfitID.String() + `"}`,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, outfitID).
					Return(service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Office Fit", Status: service.OutfitDayWorn}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="day-2026-12-01"`, `hx-swap-oob="true"`, "Office Fit", "Logged Office Fit as worn"},
		},
		{
			name: "plans outfit for future day",
			date: "2030-01-01",
			body: `{"outfit_id":"` + outfitID.String() + `"}`,
			setupMock: func(cal *mocks.MockCalendarService) {
				future := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
				cal.EXPECT().SetOutfitDay(mock.Anything, future, mock.Anything, outfitID).
					Return(service.OutfitDay{Day: future, OutfitID: outfitID, OutfitName: "Office Fit", Status: service.OutfitDayPlanned}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="day-2030-01-01"`, "Office Fit", "Planned Office Fit", "/calendar/days/2030-01-01/edit"},
		},
		{
			name: "outfit not found",
			date: "2026-12-01",
			body: `{"outfit_id":"` + outfitID.String() + `"}`,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, outfitID).Return(service.OutfitDay{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Outfit not found"},
		},
		{
			name: "service error",
			date: "2026-12-01",
			body: `{"outfit_id":"` + outfitID.String() + `"}`,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, outfitID).Return(service.OutfitDay{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save day"},
		},
		{name: "invalid date", date: "01-12-2026", body: `{"outfit_id":"` + outfitID.String() + `"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid date"}},
		{name: "invalid json", date: "2026-12-01", body: `{`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{name: "missing outfit", date: "2026-12-01", body: `{}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Pick an outfit"}},
		{
			name:       "label too long shows form errors",
			date:       "2026-12-01",
			body:       fmt.Sprintf(`{"outfit_id":%q,"label":%q}`, outfitID, strings.Repeat("a", 41)),
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{`role="alert"`, "Use at most 40 characters."},
			notInBody:  []string{"Pick an outfit"},
		},
		{name: "outfit id not a uuid", date: "2026-12-01", body: `{"outfit_id":"nope"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Pick an outfit"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _ := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}

			req := authedRequest(t, http.MethodPut, "/calendar/days/"+tt.date, strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", tt.date)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler.SetDay(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantStatus == http.StatusOK {
				assert.Equal(t, "calendar-day-changed", w.Header().Get("HX-Trigger"), "reloads forecast badges")
			}
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_ConfirmDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		date       string
		setupMock  func(*mocks.MockCalendarService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "marks planned day worn",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ConfirmOutfitDay(mock.Anything, day, mock.Anything).
					Return(service.OutfitDay{Day: day, OutfitName: "Office Fit", Status: service.OutfitDayWorn}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="day-2026-12-01"`, `hx-swap-oob="true"`, "bg-secondary", "Logged Office Fit as worn"},
		},
		{
			name: "future day",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ConfirmOutfitDay(mock.Anything, day, mock.Anything).Return(service.OutfitDay{}, service.ErrFutureDay)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"future day"},
		},
		{
			name: "no planned outfit",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ConfirmOutfitDay(mock.Anything, day, mock.Anything).Return(service.OutfitDay{}, service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No planned outfit"},
		},
		{
			name: "service error",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ConfirmOutfitDay(mock.Anything, day, mock.Anything).Return(service.OutfitDay{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save day"},
		},
		{name: "invalid date", date: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid date"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _ := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}

			req := authedRequest(t, http.MethodPost, "/calendar/days/"+tt.date+"/worn", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", tt.date)
			w := httptest.NewRecorder()

			handler.ConfirmDay(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_ShowForecast(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	planned := service.OutfitDay{Day: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), OutfitName: "Work", Status: service.OutfitDayPlanned}
	plannedOutside := service.OutfitDay{Day: time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), OutfitName: "Party", Status: service.OutfitDayPlanned}
	worn := service.OutfitDay{Day: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), OutfitName: "Gym", Status: service.OutfitDayWorn}
	forecast := map[string]service.Weather{
		"2026-12-09": {Code: 0, TempMax: 12},
		"2026-12-10": {Code: 61, TempMin: 6.8, TempMax: 9.6, PrecipChance: 45},
	}

	tests := []struct {
		name       string
		query      string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockCalendarForecaster)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:  "badges only planned days with a forecast",
			query: "?from=2026-11-30&to=2027-01-03",
			setupMock: func(cal *mocks.MockCalendarService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, from, to).Return([]service.OutfitDay{worn, planned, plannedOutside}, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(forecast, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="forecast-2026-12-10"`, `hx-swap-oob="true"`, "🌧️ 10°", "Rain, 7–10°C, 45% chance of rain"},
			notInBody:  []string{"forecast-2026-12-09", "forecast-2026-12-28", "☀️"},
		},
		{
			name:  "no forecast renders nothing",
			query: "?from=2026-11-30&to=2027-01-03",
			setupMock: func(cal *mocks.MockCalendarService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, from, to).Return([]service.OutfitDay{planned}, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			notInBody:  []string{"forecast-"},
		},
		{
			name:  "calendar error renders nothing",
			query: "?from=2026-11-30&to=2027-01-03",
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, from, to).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			notInBody:  []string{"forecast-"},
		},
		{
			name:  "weather error renders nothing",
			query: "?from=2026-11-30&to=2027-01-03",
			setupMock: func(cal *mocks.MockCalendarService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, from, to).Return([]service.OutfitDay{planned}, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			notInBody:  []string{"forecast-"},
		},
		{
			name:  "month param still works",
			query: "?month=2026-12",
			setupMock: func(cal *mocks.MockCalendarService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, from, to).Return([]service.OutfitDay{planned}, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(forecast, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="forecast-2026-12-10"`},
		},
		{name: "invalid month", query: "?month=nope", wantStatus: http.StatusBadRequest},
		{name: "invalid range", query: "?from=2026-12-01&to=nope", wantStatus: http.StatusBadRequest},
		{name: "range too long", query: "?from=2026-01-01&to=2026-12-31", wantStatus: http.StatusBadRequest},
		{name: "range reversed", query: "?from=2026-12-31&to=2026-12-01", wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, weather := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal, weather)
			}

			w := httptest.NewRecorder()
			handler.ShowForecast(w, authedRequest(t, http.MethodGet, "/calendar/forecast"+tt.query, nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_EditDayForecast(t *testing.T) {
	t.Parallel()

	y, m, d := time.Now().UTC().Date()
	inWindow := time.Date(y, m, d+3, 0, 0, 0, 0, time.UTC)
	rain := service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.6, PrecipChance: 45}

	tests := []struct {
		name       string
		forecast   map[string]service.Weather
		err        error
		wantInBody []string
		notInBody  []string
	}{
		{
			name:       "shows the day's forecast",
			forecast:   map[string]service.Weather{inWindow.Format(time.DateOnly): rain},
			wantInBody: []string{"Forecast: Rain, 7–10°C, 45% chance of rain"},
		},
		{name: "no forecast for the day", forecast: map[string]service.Weather{}, notInBody: []string{"Forecast:"}},
		{name: "forecast error is left out", err: assert.AnError, notInBody: []string{"Forecast:"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			cal.EXPECT().GetEntries(mock.Anything, inWindow).Return(nil, nil)
			outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
			outfits.EXPECT().SuggestForDay(mock.Anything, inWindow, mock.Anything, 3).Return(nil, nil).Maybe()
			weather.EXPECT().Forecast(mock.Anything).Return(tt.forecast, tt.err)

			date := inWindow.Format(time.DateOnly)
			req := authedRequest(t, http.MethodGet, "/calendar/days/"+date+"/edit", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", date)
			w := httptest.NewRecorder()

			handler.EditDay(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_WeekView(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	od := service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Office Fit", Status: service.OutfitDayWorn}

	tests := []struct {
		name    string
		query   string
		want    []string
		missing []string
	}{
		{name: "week keeps compact cells", query: "?view=week", want: []string{"/edit?view=week"}, missing: []string{"md:min-h-40"}},
		{name: "month keeps small cells", query: "", want: []string{"min-h-16"}, missing: []string{"md:min-h-40", "view=week"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			t.Run("edit", func(t *testing.T) {
				handler, cal, outfits, _ := setupCalendarTest(t)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{od}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: outfitID, Name: "Office Fit"}}, nil)
				outfits.EXPECT().SuggestForDay(mock.Anything, day, mock.Anything, 3).Return(nil, nil).Maybe()
				outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil)

				req := authedRequest(t, http.MethodGet, "/calendar/days/2026-12-01/edit"+tt.query, nil, uuid.Must(uuid.NewV7()))
				req.SetPathValue("date", "2026-12-01")
				w := httptest.NewRecorder()
				handler.EditDay(w, req)

				assert.Equal(t, http.StatusOK, w.Code)
				for _, path := range []string{`hx-put="/calendar/days/2026-12-01`, `hx-delete="/calendar/days/2026-12-01`} {
					assert.Contains(t, w.Body.String(), path+tt.query+`"`)
				}
			})

			t.Run("set", func(t *testing.T) {
				handler, cal, _, _ := setupCalendarTest(t)
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, outfitID).Return(od, nil)

				req := authedRequest(t, http.MethodPut, "/calendar/days/2026-12-01"+tt.query, strings.NewReader(`{"outfit_id":"`+outfitID.String()+`"}`), uuid.Must(uuid.NewV7()))
				req.SetPathValue("date", "2026-12-01")
				w := httptest.NewRecorder()
				handler.SetDay(w, req)

				assert.Equal(t, http.StatusOK, w.Code)
				for _, s := range tt.want {
					assert.Contains(t, w.Body.String(), s)
				}
				for _, s := range tt.missing {
					assert.NotContains(t, w.Body.String(), s)
				}
			})

			t.Run("clear", func(t *testing.T) {
				handler, cal, _, _ := setupCalendarTest(t)
				cal.EXPECT().ClearOutfitDay(mock.Anything, day).Return(nil)

				req := authedRequest(t, http.MethodDelete, "/calendar/days/2026-12-01"+tt.query, nil, uuid.Must(uuid.NewV7()))
				req.SetPathValue("date", "2026-12-01")
				w := httptest.NewRecorder()
				handler.ClearDay(w, req)

				assert.Equal(t, http.StatusOK, w.Code)
				for _, s := range tt.want {
					assert.Contains(t, w.Body.String(), s)
				}
			})
		})
	}
}

func TestUnitCalendarHandler_ClearDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		date       string
		setupMock  func(*mocks.MockCalendarService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "clears day",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearOutfitDay(mock.Anything, day).Return(nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="day-2026-12-01"`, `hx-swap-oob="true"`, "Day cleared"},
		},
		{
			name: "service error",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearOutfitDay(mock.Anything, day).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to clear day"},
		},
		{name: "invalid date", date: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid date"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _ := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}

			req := authedRequest(t, http.MethodDelete, "/calendar/days/"+tt.date, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", tt.date)
			w := httptest.NewRecorder()

			handler.ClearDay(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_EditDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	workID := uuid.Must(uuid.NewV7())
	entryA, entryB := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		date       string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockOutfitService)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name: "future day plans",
			date: "2030-01-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				future := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
				cal.EXPECT().GetEntries(mock.Anything, future).Return(nil, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Plan", "Planning logs no wears"},
			notInBody:  []string{"Log wear"},
		},
		{
			name: "past planned day offers wore it",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{service.OutfitDay{Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayPlanned}}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"You planned Work", `hx-post="/calendar/days/2026-12-01/worn"`, "Wore it", "Clear"},
		},
		{
			name: "future planned day has no wore it",
			date: "2030-01-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				future := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
				cal.EXPECT().GetEntries(mock.Anything, future).Return([]service.OutfitDay{service.OutfitDay{Day: future, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayPlanned}}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Plan", "Clear"},
			notInBody:  []string{"Wore it", "/worn"},
		},
		{
			name: "assigned day preselects outfit and offers clear",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{service.OutfitDay{Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayWorn}}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}, {ID: uuid.Must(uuid.NewV7()), Name: "Gym"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Tuesday 1 December", "Gym", "Clear", "Log wear"},
			notInBody:  []string{"Wore it"},
		},
		{
			name: "archived outfits are excluded from the picker",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{service.OutfitDay{Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayWorn}}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{
					{ID: workID, Name: "Work"},
					{ID: uuid.Must(uuid.NewV7()), Name: "Sold Fit", Archived: true},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Work", "Log wear"},
			notInBody:  []string{"Sold Fit"},
		},
		{
			name: "empty day has no clear button",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return(nil, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Work", "Log wear"},
			notInBody:  []string{"hx-delete"},
		},
		{
			name: "single outfit keeps the date flow and offers another",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{{ID: entryA, Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayWorn}}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`hx-put="/calendar/days/2026-12-01"`, `@htmx:after-request="if ($event.detail.successful) close()"`, "+ Add another outfit", "/edit?entries=1&amp;add=1"},
			notInBody:  []string{"/entries/"},
		},
		{
			name: "several outfits switch to entry editing",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{
					{ID: entryA, Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayWorn},
					{ID: entryB, Day: day, OutfitID: workID, OutfitName: "Gym", Status: service.OutfitDayWorn},
				}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Outfits for this day", fmt.Sprintf(`hx-put="/calendar/days/2026-12-01/entries/%s"`, entryA), "+ Add outfit"},
			notInBody:  []string{"if ($event.detail.successful) close()", "+ Add another outfit"},
		},
		{
			name: "no outfits yet",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return(nil, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"no outfits yet", "/outfits/new"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, _ := setupCalendarTest(t)
			tt.setupMock(cal, outfits)
			outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().SuggestForDay(mock.Anything, mock.Anything, mock.Anything, 3).Return(nil, nil).Maybe()

			req := authedRequest(t, http.MethodGet, "/calendar/days/"+tt.date+"/edit", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", tt.date)
			w := httptest.NewRecorder()

			handler.EditDay(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_SetDayItems(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tee, chinos := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	swapped := service.OutfitDay{Day: day, OutfitName: "Work", Status: service.OutfitDayWorn, Swapped: true, Items: []service.Item{{ID: tee, Name: "Tee", Category: "Tops"}}}

	tests := []struct {
		name       string
		method     string
		form       url.Values
		setupMock  func(*mocks.MockCalendarService)
		wantStatus int
		wantInBody []string
	}{
		{
			name:   "saves the swapped set and redraws the day with its items",
			method: http.MethodPut,
			form:   url.Values{"item_ids": {tee.String(), chinos.String()}},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetDayItems(mock.Anything, day, []uuid.UUID{tee, chinos}).Return(service.OutfitDay{Day: day, OutfitName: "Work", Swapped: true}, nil)
				cal.EXPECT().GetDay(mock.Anything, day).Return(&swapped, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="day-2026-12-01"`, `hx-swap-oob="true"`, "swapped", "Swapped for this day", "Tee"},
		},
		{
			name:   "removed rows are skipped",
			method: http.MethodPut,
			form:   url.Values{"item_ids": {tee.String(), ""}},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetDayItems(mock.Anything, day, []uuid.UUID{tee}).Return(swapped, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Swapped for this day"},
		},
		{
			name:   "reset goes back to the outfit",
			method: http.MethodDelete,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetDayItems(mock.Anything, day, []uuid.UUID(nil)).Return(service.OutfitDay{Day: day, OutfitName: "Work", Status: service.OutfitDayWorn}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Back to Work"},
		},
		{name: "removing every item is rejected", method: http.MethodPut, form: url.Values{"item_ids": {""}}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Keep at least one item"}},
		{name: "item id not a uuid", method: http.MethodPut, form: url.Values{"item_ids": {"nope"}}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Keep at least one item"}},
		{
			name:   "no outfit on the day",
			method: http.MethodPut,
			form:   url.Values{"item_ids": {tee.String()}},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetDayItems(mock.Anything, day, []uuid.UUID{tee}).Return(service.OutfitDay{}, service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No outfit on this day"},
		},
		{
			name:   "service error",
			method: http.MethodPut,
			form:   url.Values{"item_ids": {tee.String()}},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().SetDayItems(mock.Anything, day, []uuid.UUID{tee}).Return(service.OutfitDay{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save swaps"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _ := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}
			cal.EXPECT().GetDay(mock.Anything, day).Return(nil, nil).Maybe()

			req := authedRequest(t, tt.method, "/calendar/days/2026-12-01/items", strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-01")
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			if tt.method == http.MethodDelete {
				handler.ResetDayItems(w, req)
			} else {
				handler.SetDayItems(w, req)
			}

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_SetDayOccasions(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	work := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Work"}
	prayer := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Friday prayer"}
	saved := func(occasions ...service.Occasion) service.OutfitDay {
		return service.OutfitDay{Day: day, OutfitName: "Work fit", Status: service.OutfitDayWorn, Occasions: occasions}
	}

	tests := []struct {
		name       string
		form       url.Values
		setupMock  func(*mocks.MockCalendarService, *mocks.MockCalendarOccasions)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name: "saves the ticked occasions and redraws picker and cell",
			form: url.Values{"occasion_ids": {work.ID.String()}},
			setupMock: func(cal *mocks.MockCalendarService, occ *mocks.MockCalendarOccasions) {
				cal.EXPECT().SetDayOccasions(mock.Anything, day, []uuid.UUID{work.ID}).Return(saved(work), nil)
				occ.EXPECT().Active(mock.Anything).Return([]service.Occasion{prayer, work}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="day-occasions"`, `value="` + work.ID.String() + `" checked`, `id="day-2026-12-01"`, `hx-swap-oob="true"`},
			notInBody:  []string{"Added"},
		},
		{
			name: "a new name is created and ticked",
			form: url.Values{"occasion_ids": {work.ID.String()}, "new": {"Friday prayer"}},
			setupMock: func(cal *mocks.MockCalendarService, occ *mocks.MockCalendarOccasions) {
				occ.EXPECT().Ensure(mock.Anything, "Friday prayer").Return(prayer, nil)
				cal.EXPECT().SetDayOccasions(mock.Anything, day, []uuid.UUID{work.ID, prayer.ID}).Return(saved(prayer, work), nil)
				occ.EXPECT().Active(mock.Anything).Return([]service.Occasion{prayer, work}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Added Friday prayer", `value="` + prayer.ID.String() + `" checked`},
		},
		{
			name: "blank new name is ignored and nothing ticked clears",
			form: url.Values{"new": {"   "}},
			setupMock: func(cal *mocks.MockCalendarService, occ *mocks.MockCalendarOccasions) {
				cal.EXPECT().SetDayOccasions(mock.Anything, day, []uuid.UUID{}).Return(saved(), nil)
				occ.EXPECT().Active(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
		},
		{name: "bad occasion id", form: url.Values{"occasion_ids": {"nope"}}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid occasion"}},
		{
			name: "invalid new name",
			form: url.Values{"new": {strings.Repeat("a", 40)}},
			setupMock: func(_ *mocks.MockCalendarService, occ *mocks.MockCalendarOccasions) {
				occ.EXPECT().Ensure(mock.Anything, strings.Repeat("a", 40)).Return(service.Occasion{}, service.ErrInvalidOccasionName)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Occasion names are 1 to 32 characters"},
		},
		{
			name: "no outfit on day",
			form: url.Values{"occasion_ids": {work.ID.String()}},
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockCalendarOccasions) {
				cal.EXPECT().SetDayOccasions(mock.Anything, day, []uuid.UUID{work.ID}).Return(service.OutfitDay{}, service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No outfit on this day"},
		},
		{
			name: "service error",
			form: url.Values{"occasion_ids": {work.ID.String()}},
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockCalendarOccasions) {
				cal.EXPECT().SetDayOccasions(mock.Anything, day, []uuid.UUID{work.ID}).Return(service.OutfitDay{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save occasions"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _, occ := setupCalendarOccasionsTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal, occ)
			}

			req := authedRequest(t, http.MethodPut, "/calendar/days/2026-12-01/occasions", strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-01")
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.SetDayOccasions(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_SetEntryOccasions(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	entryID := uuid.Must(uuid.NewV7())
	work := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Work"}
	prayer := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Friday prayer"}
	entry := func(occasions ...service.Occasion) service.OutfitDay {
		return service.OutfitDay{ID: entryID, Day: day, OutfitName: "Work fit", Status: service.OutfitDayWorn, Occasions: occasions}
	}
	ref := service.EntryRef{Day: day, ID: entryID}

	tests := []struct {
		name       string
		form       url.Values
		ids        []uuid.UUID
		saved      service.OutfitDay
		ensure     bool
		wantInBody []string
		notInBody  []string
	}{
		{
			name:       "ticking an occasion says the occasions changed",
			form:       url.Values{"occasion_ids": {work.ID.String()}},
			ids:        []uuid.UUID{work.ID},
			saved:      entry(work),
			wantInBody: []string{"Occasions updated"},
			notInBody:  []string{"Added"},
		},
		{
			name:       "a new occasion names what was added",
			form:       url.Values{"occasion_ids": {work.ID.String()}, "new": {"Friday prayer"}},
			ids:        []uuid.UUID{work.ID, prayer.ID},
			saved:      entry(prayer, work),
			ensure:     true,
			wantInBody: []string{"Added Friday prayer"},
			notInBody:  []string{"Occasions updated"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather, occ := setupCalendarOccasionsTest(t)
			if tt.ensure {
				occ.EXPECT().Ensure(mock.Anything, "Friday prayer").Return(prayer, nil)
			}
			cal.EXPECT().SetEntryOccasions(mock.Anything, service.SetCalendarEntryOccasionsInput{Ref: ref, OccasionIDs: tt.ids}).Return(tt.saved, nil)
			cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{tt.saved}, nil)
			occ.EXPECT().Active(mock.Anything).Return([]service.Occasion{prayer, work}, nil).Maybe()
			outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().SuggestForDay(mock.Anything, day, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil).Maybe()
			weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()

			req := authedRequest(t, http.MethodPut, fmt.Sprintf("/calendar/days/2026-12-01/entries/%s/occasions", entryID), strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-01")
			req.SetPathValue("entry", entryID.String())
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.SetDayOccasions(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_SaveDayAsOutfit(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV7())
	tee, chinos := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	newID := uuid.Must(uuid.NewV7())
	swappedDay := &service.OutfitDay{Day: day, OutfitName: "Work", Status: service.OutfitDayWorn, Swapped: true, Items: []service.Item{{ID: tee}, {ID: chinos}}}

	tests := []struct {
		name       string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockOutfitService)
		wantStatus int
		wantHeader string
		wantInBody []string
	}{
		{
			name: "creates the outfit and points the day at it",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(swappedDay, nil)
				outfits.EXPECT().GetOutfit(mock.Anything, swappedDay.OutfitID).Return(service.Outfit{Name: "Work", Tags: []string{"work"}}, nil)
				outfits.EXPECT().CreateOutfit(mock.Anything, userID, service.CreateOutfitInput{Name: "Work (swap)", Tags: []string{"work"}, ItemIDs: []uuid.UUID{tee, chinos}}).
					Return(service.Outfit{ID: newID, Name: "Work (swap)"}, nil)
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, newID).Return(service.OutfitDay{}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: "/outfits/" + newID.String(),
		},
		{
			name: "a day without swaps is rejected",
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(&service.OutfitDay{Day: day, OutfitName: "Work"}, nil)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"No swaps to save"},
		},
		{
			name: "an empty day is not found",
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(nil, nil)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No outfit on this day"},
		},
		{
			name: "create error",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(swappedDay, nil)
				outfits.EXPECT().GetOutfit(mock.Anything, swappedDay.OutfitID).Return(service.Outfit{Name: "Work"}, nil)
				outfits.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save outfit"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, _ := setupCalendarTest(t)
			tt.setupMock(cal, outfits)

			req := authedRequest(t, http.MethodPost, "/calendar/days/2026-12-01/save-outfit", nil, userID)
			req.SetPathValue("date", "2026-12-01")
			w := httptest.NewRecorder()

			handler.SaveDayAsOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantHeader, w.Header().Get("HX-Redirect"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_ShowPanel(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockOutfitService, *mocks.MockCalendarForecaster)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name: "renders today card and coming days",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything, "", 6).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Today", "Coming up", "Nothing planned yet."},
			notInBody:  []string{"Fill empty days"},
		},
		{
			name: "shows fill button when empty days and outfits exist",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything, "", 6).Return([]service.Outfit{{ID: outfitID, Name: "Never Worn"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"✨ Fill empty days"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			tt.setupMock(cal, outfits, weather)

			w := httptest.NewRecorder()
			handler.ShowPanel(w, authedRequest(t, http.MethodGet, "/calendar/panel", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_FillEmptyDays(t *testing.T) {
	t.Parallel()

	y, m, d := time.Now().UTC().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())

	allPlanned := make([]service.OutfitDay, 6)
	for i := range allPlanned {
		allPlanned[i] = service.OutfitDay{Day: today.AddDate(0, 0, i+1), OutfitName: "Work"}
	}

	tests := []struct {
		name       string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockOutfitService, *mocks.MockCalendarForecaster)
		wantStatus int
		wantHeader string
		wantInBody []string
	}{
		{
			name: "fills one empty day",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, today.AddDate(0, 0, 1), today.AddDate(0, 0, 6)).Return(nil, nil)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				outfits.EXPECT().ListNotWornLately(mock.Anything, today.AddDate(0, 0, -service.NotWornDays), "", 6).Return([]service.Outfit{{ID: outfitID, Name: "Never Worn"}}, nil)
				cal.EXPECT().SetOutfitDay(mock.Anything, today.AddDate(0, 0, 1), today, outfitID).Return(service.OutfitDay{}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: "calendar-day-changed",
			wantInBody: []string{"Planned 1 empty days"},
		},
		{
			name: "no empty days to fill",
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockOutfitService, _ *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, today.AddDate(0, 0, 1), today.AddDate(0, 0, 6)).Return(allPlanned, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No empty days to fill"},
		},
		{
			name: "no outfits to fill with",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, today.AddDate(0, 0, 1), today.AddDate(0, 0, 6)).Return(nil, nil)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything, "", 6).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No outfits to fill with"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			tt.setupMock(cal, outfits, weather)

			w := httptest.NewRecorder()
			handler.FillEmptyDays(w, authedRequest(t, http.MethodPost, "/calendar/fill", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantHeader, w.Header().Get("HX-Trigger"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func setupCalendarTest(t *testing.T) (*handlers.CalendarHandler, *mocks.MockCalendarService, *mocks.MockOutfitService, *mocks.MockCalendarForecaster) {
	t.Helper()

	handler, cal, outfits, weather, occasions := setupCalendarOccasionsTest(t)
	occasions.EXPECT().Active(mock.Anything).Return(nil, nil).Maybe()
	return handler, cal, outfits, weather
}

func setupCalendarOccasionsTest(t *testing.T) (*handlers.CalendarHandler, *mocks.MockCalendarService, *mocks.MockOutfitService, *mocks.MockCalendarForecaster, *mocks.MockCalendarOccasions) {
	t.Helper()

	cal := mocks.NewMockCalendarService(t)
	outfits := mocks.NewMockOutfitService(t)
	weather := mocks.NewMockCalendarForecaster(t)
	occasions := mocks.NewMockCalendarOccasions(t)
	handler := handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Calendar:  cal,
		Outfits:   outfits,
		Weather:   weather,
		Occasions: occasions,
		Validate:  httptransport.NewRequestValidator(),
	})
	return handler, cal, outfits, weather, occasions
}
