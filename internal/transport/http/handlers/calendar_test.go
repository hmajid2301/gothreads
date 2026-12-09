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

	"gothreads/internal/service"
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
				cal.EXPECT().ListMonth(mock.Anything, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)).Return([]service.OutfitDay{
					{Day: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), OutfitName: "Office Fit"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"November 2026", "Office Fit", `id="day-2026-11-03"`, "/calendar?month=2026-10", "/calendar?month=2026-12"},
		},
		{name: "invalid month", query: "?month=nope", wantStatus: http.StatusBadRequest},
		{
			name:  "service error",
			query: "?month=2026-11",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListMonth(mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _ := setupCalendarTest(t)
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
		{name: "outfit id not a uuid", date: "2026-12-01", body: `{"outfit_id":"nope"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Pick an outfit"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _ := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}

			req := authedRequest(t, http.MethodPut, "/calendar/days/"+tt.date, strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", tt.date)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler.SetDay(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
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

			handler, cal, _ := setupCalendarTest(t)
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

			handler, cal, _ := setupCalendarTest(t)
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
				cal.EXPECT().GetDay(mock.Anything, future).Return(nil, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Outfit planned", "Planning logs no wears"},
			notInBody:  []string{"Outfit worn"},
		},
		{
			name: "past planned day offers wore it",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(&service.OutfitDay{Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayPlanned}, nil)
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
				cal.EXPECT().GetDay(mock.Anything, future).Return(&service.OutfitDay{Day: future, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayPlanned}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Outfit planned", "Clear"},
			notInBody:  []string{"Wore it", "/worn"},
		},
		{
			name: "assigned day preselects outfit and offers clear",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(&service.OutfitDay{Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayWorn}, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}, {ID: uuid.Must(uuid.NewV7()), Name: "Gym"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Tuesday 1 December", `value="` + workID.String() + `" selected`, "Gym", "Clear", "Outfit worn"},
			notInBody:  []string{"Wore it"},
		},
		{
			name: "empty day has no clear button",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(nil, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{{ID: workID, Name: "Work"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Work", "Save"},
			notInBody:  []string{"hx-delete"},
		},
		{
			name: "no outfits yet",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(nil, nil)
				outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"no outfits yet", "/outfits/new"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits := setupCalendarTest(t)
			tt.setupMock(cal, outfits)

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

func setupCalendarTest(t *testing.T) (*handlers.CalendarHandler, *mocks.MockCalendarService, *mocks.MockOutfitService) {
	t.Helper()

	cal := mocks.NewMockCalendarService(t)
	outfits := mocks.NewMockOutfitService(t)
	return handlers.NewCalendarHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), cal, outfits), cal, outfits
}
