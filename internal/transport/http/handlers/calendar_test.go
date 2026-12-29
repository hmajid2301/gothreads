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

	"gothreads/internal/clock"
	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_ShowCalendar(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		query         string
		setupMock     func(*mocks.MockCalendarService)
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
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
				"November 2026", "Office Fit", `id="day-2026-11-03"`, "/calendar?month=2026-10", "/calendar?month=2026-12",
				`href="/calendar?view=week&amp;date=2026-11-20"`, `href="/calendar?month=2026-11" aria-current="page"`,
				`hx-get="/calendar/forecast?from=2026-10-26&amp;to=2026-12-06"`, "min-h-14", "md:min-h-24", `hx-get="/calendar/days/2026-11-01/edit?panel=1"`,
				`id="calendar-fill"`, `hx-post="/calendar/fill?month=2026-11"`, "Fill 10 empty days", ">10</b> empty days ahead",
				`id="calendar-key"`, `hx-get="/calendar/summary?month=2026-11"`, `hx-trigger="calendar-day-changed from:body"`,
			},
			wantNotInBody: []string{"Spillover Fit"},
		},
		{
			name:  "renders the week containing date",
			query: "?view=week&date=2026-12-31",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)).Return([]service.OutfitDay{
					{Day: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC), OutfitName: "New Year Fit"},
				}, nil)
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				"28 December 2026 – 3 January 2027", "New Year Fit", `id="day-2027-01-03"`,
				`href="/calendar?view=week&amp;date=2026-12-21"`, `href="/calendar?view=week&amp;date=2027-01-04"`,
				`aria-label="Previous week"`, `href="/calendar?month=2026-12"`, `href="/calendar?view=week&amp;date=2026-12-31" aria-current="page"`,
				`hx-get="/calendar/forecast?from=2026-12-28&amp;to=2027-01-03"`, `hx-get="/calendar/days/2026-12-28/edit?panel=1&amp;view=week"`, "lg:min-h-64", `id="calendar-grid"`,
				`hx-get="/calendar/summary?view=week&amp;date=2026-12-31"`, `hx-post="/calendar/fill?view=week&amp;date=2026-12-31"`, "Fill 6 empty days",
				">December at a glance</h2>",
			},
		},
		{
			name:  "opens on this week by default with the month at a glance",
			query: "",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return([]service.OutfitDay{
					{Day: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayWorn, Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber"}}},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				">16 – 22 November</h1>", ">This week</span>", `href="/calendar?view=week&amp;date=2026-11-20" aria-current="page"`, `href="/calendar?month=2026-11"`,
				">November at a glance</h2>", `title="Tue 3 · Rust Bomber"`, `aria-label="Pick a day"`, `aria-labelledby="day-editor-title"`,
			},
			wantNotInBody: []string{`id="day-panel"`},
		},
		{
			name:  "a date on its own opens that week",
			query: "?date=2026-12-02",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"30 Nov – 6 Dec", ">December at a glance</h2>"},
		},
		{
			name:  "view=month opens this month",
			query: "?view=month",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{">November 2026</h1>", `id="day-editor"`, `href="/calendar?month=2026-11" aria-current="page"`},
			wantNotInBody: []string{"at a glance", `aria-label="Pick a day"`, `id="day-panel"`, `hx-trigger="load" :hx-vals`},
		},
		{
			name:  "the week still shows when the glance fails to load",
			query: "?view=week&date=2026-11-20",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return(nil, assert.AnError)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{">16 – 22 November</h1>", `id="calendar-grid"`},
			wantNotInBody: []string{"at a glance"},
		},
		{
			name:  "fill button and subtitle count the same empty days ahead",
			query: "?month=2026-11",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return([]service.OutfitDay{
					{Day: today.AddDate(0, 0, 1)}, {Day: today.AddDate(0, 0, 1)}, {Day: today.AddDate(0, 0, 3)},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Fill 8 empty days", ">8</b> empty days ahead"},
		},
		{
			name:  "fill button is off with nothing to fill",
			query: "?month=2026-11",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return(plannedDays(today, 10), nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Nothing to fill", ` disabled aria-describedby="calendar-fill-why"`, "Every day ahead has an outfit."},
			wantNotInBody: []string{"empty days ahead"},
		},
		{
			name:  "a past month has no days left to fill",
			query: "?month=2026-10",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Nothing to fill", "No days left to plan this month."},
			wantNotInBody: []string{"Every day ahead has an outfit."},
		},
		{
			name:  "a day picks its month and opens in the drawer",
			query: "?day=2026-11-20",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"November 2026", `selected: &#34;2026-11-20&#34;`, `id="day-editor"`, `hx-get="/calendar/days/2026-11-20/edit?panel=1" hx-trigger="load"`},
			wantNotInBody: []string{`id="day-panel"`},
		},
		{
			name:  "a day in the week view picks its week and opens in the drawer",
			query: "?view=week&day=2027-01-04",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{">4 – 10 January</h1>", `selected: &#34;2027-01-04&#34;`, `hx-get="/calendar/days/2027-01-04/edit?panel=1&amp;view=week" hx-trigger="load"`},
		},
		{
			name:          "a day outside the requested week does not open the drawer",
			query:         "?view=week&date=2026-11-20&day=2026-12-25",
			setupMock:     anyRange,
			wantStatus:    http.StatusOK,
			wantInBody:    []string{">16 – 22 November</h1>", `selected: &#34;2026-11-16&#34;`},
			wantNotInBody: []string{`hx-trigger="load" :hx-vals`},
		},

		{
			name:          "a late day links to the next month without skipping a short one",
			query:         "?day=2027-01-31",
			setupMock:     anyRange,
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"January 2027", `selected: &#34;2027-01-31&#34;`, `href="/calendar?month=2026-12" aria-label="Previous month"`, `href="/calendar?month=2027-02" aria-label="Next month"`, `href="/calendar?view=week&amp;date=2027-01-31"`},
			wantNotInBody: []string{"/calendar?month=2027-03"},
		},
		{
			name:          "the last day of the year links back a month and on into the next year",
			query:         "?day=2026-12-31",
			setupMock:     anyRange,
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"December 2026", `selected: &#34;2026-12-31&#34;`, `href="/calendar?month=2026-11" aria-label="Previous month"`, `href="/calendar?month=2027-01" aria-label="Next month"`},
			wantNotInBody: []string{`href="/calendar?month=2026-12" aria-label="Previous month"`},
		},
		{
			name:          "the 29th after February links back to February",
			query:         "?day=2027-03-29",
			setupMock:     anyRange,
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"March 2027", `href="/calendar?month=2027-02" aria-label="Previous month"`, `href="/calendar?month=2027-04" aria-label="Next month"`},
			wantNotInBody: []string{`href="/calendar?month=2027-03" aria-label="Previous month"`},
		},
		{
			name:          "the 30th of January links back into the old year and on to February",
			query:         "?day=2027-01-30",
			setupMock:     anyRange,
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"January 2027", `href="/calendar?month=2026-12" aria-label="Previous month"`, `href="/calendar?month=2027-02" aria-label="Next month"`},
			wantNotInBody: []string{"/calendar?month=2027-03"},
		},
		{
			name:  "a day outside the requested month is ignored",
			query: "?month=2020-02&day=2020-03-05",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"February 2020", `selected: &#34;2020-02-01&#34;`},
		},
		{name: "invalid day", query: "?day=nope", wantStatus: http.StatusBadRequest},
		{name: "invalid week day", query: "?view=week&day=nope", wantStatus: http.StatusBadRequest},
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

			handler, cal, outfits, weather := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}
			allowWeekTries(cal, outfits, weather)

			req := authedRequest(t, http.MethodGet, "/calendar"+tt.query, nil, uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))

			w := httptest.NewRecorder()
			handler.ShowCalendar(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_ShowSummary(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		query         string
		setupMock     func(*mocks.MockCalendarService)
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name:  "month refreshes the fill button and the key",
			query: "?month=2026-11",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return([]service.OutfitDay{
					{Day: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayWorn},
					{Day: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayPlanned},
					{Day: today.AddDate(0, 0, 2), Status: service.OutfitDayPlanned},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="calendar-fill" hx-swap-oob="true"`, "Fill 9 empty days",
				`id="calendar-summary" hx-swap-oob="true"`, ">1 of 20</b> days logged", ">9</b> empty days ahead",
			},
			wantNotInBody: []string{`id="calendar-grid"`, "calendar-empty-days"},
		},
		{
			name:  "a cleared plan frees a day to fill",
			query: "?month=2026-11",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)).Return(plannedDays(today, 10)[1:], nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Fill 1 empty day"},
			wantNotInBody: []string{" disabled "},
		},
		{
			name:  "week refreshes only the fill button",
			query: "?view=week&date=2026-12-31",
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)).
					Return(plannedDays(time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), 7), nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{`id="calendar-fill" hx-swap-oob="true"`, "Nothing to fill", `id="calendar-summary" hx-swap-oob="true"`},
			wantNotInBody: []string{`id="calendar-key"`, `id="calendar-empty-days"`},
		},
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

			req := authedRequest(t, http.MethodGet, "/calendar/summary"+tt.query, nil, uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))

			w := httptest.NewRecorder()
			handler.ShowSummary(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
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
	two := []service.OutfitDay{
		{ID: entryA, Day: day, OutfitID: outfitID, OutfitName: "Work", Status: service.OutfitDayWorn},
		{ID: entryB, Day: day, OutfitID: outfitID, OutfitName: "Gym", Status: service.OutfitDayWorn},
	}

	tests := []struct {
		name       string
		method     string
		date       string
		entry      string
		query      string
		body       string
		call       func(*handlers.CalendarHandler, http.ResponseWriter, *http.Request)
		setupMock  func(*mocks.MockCalendarService)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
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
			wantInBody: []string{"Logged Work as worn", `id="day-editor-title"`, `id="day-2026-12-01" hx-swap-oob="true"`},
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
			wantInBody: []string{"Outfit removed", `id="day-editor-title"`, `id="day-2026-12-01" hx-swap-oob="true"`},
		},
		{
			name:   "didn't wear it removes the plan",
			method: http.MethodDelete, date: "2026-12-01", entry: entryB.String(), query: "?skipped=true",
			call: (*handlers.CalendarHandler).ClearDay,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearEntry(mock.Anything, service.EntryRef{Day: day, ID: entryB}).Return(nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return(two[:1], nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Removed the plan you didn&#39;t wear", `id="day-2026-12-01" hx-swap-oob="true"`},
			notInBody:  []string{"Outfit removed"},
		},
		{
			name:   "make an entry main",
			method: http.MethodPut, date: "2026-12-01", entry: entryB.String(),
			call: (*handlers.CalendarHandler).MakeMain,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().MakeMain(mock.Anything, service.EntryRef{Day: day, ID: entryB}).Return(nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{two[1], two[0]}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Main outfit changed", `id="day-editor-title"`, `id="day-2026-12-01" hx-swap-oob="true"`},
		},
		{
			name:   "making an entry main keeps the browser's today",
			method: http.MethodPut, date: "2026-12-01", entry: entryB.String(), body: `{"today":"2026-12-01"}`,
			call: (*handlers.CalendarHandler).MakeMain,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().MakeMain(mock.Anything, service.EntryRef{Day: day, ID: entryB}).Return(nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{
					{ID: entryB, Day: day, OutfitID: outfitID, OutfitName: "Gym", Status: service.OutfitDayPlanned},
				}, nil)
				cal.EXPECT().ListRange(mock.Anything, day.AddDate(0, 0, -14), day.AddDate(0, 0, -1)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Main outfit changed", "text-xs\"> Planned</p>"},
			notInBody:  []string{"whitespace-nowrap\">Not confirmed</span>"},
		},
		{
			name:   "making an entry main with a bad body is rejected",
			method: http.MethodPut, date: "2026-12-01", entry: entryB.String(), body: `{`,
			call:       (*handlers.CalendarHandler).MakeMain,
			setupMock:  func(*mocks.MockCalendarService) {},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Invalid request"},
		},
		{
			name:   "making a missing entry main is not found",
			method: http.MethodPut, date: "2026-12-01", entry: entryB.String(),
			call: (*handlers.CalendarHandler).MakeMain,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().MakeMain(mock.Anything, service.EntryRef{Day: day, ID: entryB}).Return(service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No outfit on this day"},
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

			handler, cal, outfits, weather := setupCalendarTest(t)
			tt.setupMock(cal)
			weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{Outfits: []service.Outfit{{ID: outfitID, Name: "Work"}}}, nil).Maybe()
			outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().SuggestForDay(mock.Anything, mock.Anything, mock.Anything, 3).Return(nil, nil).Maybe()

			req := authedRequest(t, tt.method, fmt.Sprintf("/calendar/days/%s/entries/%s%s", tt.date, tt.entry, tt.query), strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)))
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
				saved := service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Office Fit", Status: service.OutfitDayWorn}
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, outfitID).Return(saved, nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{saved}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="day-2026-12-01"`, `hx-swap-oob="true"`, "Office Fit", "Logged Office Fit as worn"},
		},
		{
			name: "logging a second outfit keeps the first in the cell",
			date: "2026-12-01",
			body: `{"outfit_id":"` + outfitID.String() + `"}`,
			setupMock: func(cal *mocks.MockCalendarService) {
				saved := service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Office Fit", Status: service.OutfitDayWorn}
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, outfitID).Return(saved, nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{
					{Day: day, OutfitID: uuid.Must(uuid.NewV7()), OutfitName: "Gym Kit", Status: service.OutfitDayWorn, Main: true}, saved,
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Gym Kit", "+1 more", "Logged Office Fit as worn"},
		},
		{
			name: "replace swaps the main outfit",
			date: "2026-12-01",
			body: `{"outfit_id":"` + outfitID.String() + `","replace":true}`,
			setupMock: func(cal *mocks.MockCalendarService) {
				saved := service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Office Fit", Status: service.OutfitDayWorn}
				cal.EXPECT().ReplaceOutfitDay(mock.Anything, day, mock.Anything, outfitID).Return(saved, nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{saved}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Logged Office Fit as worn"},
		},
		{
			name: "plans outfit for future day",
			date: "2030-01-01",
			body: `{"outfit_id":"` + outfitID.String() + `"}`,
			setupMock: func(cal *mocks.MockCalendarService) {
				future := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
				saved := service.OutfitDay{Day: future, OutfitID: outfitID, OutfitName: "Office Fit", Status: service.OutfitDayPlanned}
				cal.EXPECT().SetOutfitDay(mock.Anything, future, mock.Anything, outfitID).Return(saved, nil)
				cal.EXPECT().GetEntries(mock.Anything, future).Return([]service.OutfitDay{saved}, nil)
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

	today := utcToday()
	from, to := today.AddDate(0, 0, -3), today.AddDate(0, 0, 10)
	key := func(d time.Time) string { return d.Format(time.DateOnly) }
	yesterday, tomorrow := today.AddDate(0, 0, -1), today.AddDate(0, 0, 1)
	forecast := map[string]service.Weather{
		key(yesterday): {Code: 0, TempMax: 12},
		key(tomorrow):  {Code: 61, TempMin: 6.8, TempMax: 9.6, PrecipChance: 45},
	}
	rangeQuery := fmt.Sprintf("?from=%s&to=%s", key(from), key(to))

	tests := []struct {
		name       string
		query      string
		setupMock  func(*mocks.MockCalendarForecaster)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:  "badges every upcoming day with a forecast",
			query: rangeQuery,
			setupMock: func(weather *mocks.MockCalendarForecaster) {
				weather.EXPECT().Forecast(mock.Anything).Return(forecast, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`id="forecast-%s"`, key(tomorrow)), `hx-swap-oob="true"`, "🌧️ 10°", "Rain, 7–10°C, 45% chance of rain"},
			notInBody:  []string{"forecast-" + key(yesterday), "☀️"},
		},
		{
			name:  "no forecast clears the loading slots",
			query: rangeQuery,
			setupMock: func(weather *mocks.MockCalendarForecaster) {
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`id="forecast-%s" hx-swap-oob="true"`, key(tomorrow))},
			notInBody:  []string{"Forecast:", "forecast-" + key(yesterday), "data-forecast-loading"},
		},
		{
			name:  "weather error clears the loading slots",
			query: rangeQuery,
			setupMock: func(weather *mocks.MockCalendarForecaster) {
				weather.EXPECT().Forecast(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`id="forecast-%s" hx-swap-oob="true"`, key(tomorrow))},
			notInBody:  []string{"Forecast:", "data-forecast-loading"},
		},
		{
			name:  "month param still works",
			query: "?month=" + today.Format("2006-01"),
			setupMock: func(weather *mocks.MockCalendarForecaster) {
				weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{key(today): {Code: 61}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`id="forecast-%s"`, key(today))},
		},
		{name: "invalid month", query: "?month=nope", wantStatus: http.StatusBadRequest},
		{name: "invalid range", query: "?from=2026-12-01&to=nope", wantStatus: http.StatusBadRequest},
		{name: "range too long", query: "?from=2026-01-01&to=2026-12-31", wantStatus: http.StatusBadRequest},
		{name: "range reversed", query: "?from=2026-12-31&to=2026-12-01", wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _, _, weather := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(weather)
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
			outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{}, nil)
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
		{name: "week keeps column cells", query: "?view=week", want: []string{"/edit?panel=1&amp;view=week", "lg:min-h-64 lg:p-2"}, missing: []string{"md:min-h-24"}},
		{name: "month keeps small cells", query: "", want: []string{"md:min-h-24"}, missing: []string{"view=week"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			t.Run("edit", func(t *testing.T) {
				handler, cal, outfits, _ := setupCalendarTest(t)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{od}, nil)
				outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{Outfits: []service.Outfit{{ID: outfitID, Name: "Office Fit"}}}, nil)
				outfits.EXPECT().SuggestForDay(mock.Anything, day, mock.Anything, 3).Return(nil, nil).Maybe()

				req := authedRequest(t, http.MethodGet, "/calendar/days/2026-12-01/edit"+tt.query, nil, uuid.Must(uuid.NewV7()))
				req.SetPathValue("date", "2026-12-01")
				w := httptest.NewRecorder()
				handler.EditDay(w, req)

				assert.Equal(t, http.StatusOK, w.Code)
				for _, path := range []string{`hx-put="/calendar/days/2026-12-01/occasions`, `hx-delete="/calendar/days/2026-12-01`} {
					assert.Contains(t, w.Body.String(), path+tt.query+`"`)
				}
			})

			t.Run("set", func(t *testing.T) {
				handler, cal, _, _ := setupCalendarTest(t)
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, outfitID).Return(od, nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{od}, nil)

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

func TestUnitCalendarHandler_UnlogDay(t *testing.T) {
	t.Parallel()

	entryID := uuid.Must(uuid.NewV7())
	ref := service.EntryRef{Day: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), ID: entryID}

	tests := []struct {
		name        string
		entry       string
		outcome     service.UnlogOutcome
		err         error
		skipService bool
		wantStatus  int
		wantTrigger string
		wantInBody  []string
	}{
		{name: "a logged plan goes back to planned", entry: entryID.String(), outcome: service.UnlogBackToPlanned, wantStatus: http.StatusOK, wantTrigger: "calendar-day-changed", wantInBody: []string{"Back to planned"}},
		{name: "a direct wear is removed", entry: entryID.String(), outcome: service.UnlogRemoved, wantStatus: http.StatusOK, wantTrigger: "calendar-day-changed", wantInBody: []string{"Log removed"}},
		{name: "a day that isn't worn", entry: entryID.String(), err: service.ErrOutfitDayNotWorn, wantStatus: http.StatusConflict, wantInBody: []string{"isn&#39;t logged as worn"}},
		{name: "missing entry", entry: entryID.String(), err: service.ErrOutfitDayNotFound, wantStatus: http.StatusNotFound, wantInBody: []string{"No outfit on this day"}},
		{name: "service error", entry: entryID.String(), err: assert.AnError, wantStatus: http.StatusInternalServerError, wantInBody: []string{"Failed to undo the log"}},
		{name: "invalid entry", entry: "nope", skipService: true, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid calendar outfit"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _ := setupCalendarTest(t)
			if !tt.skipService {
				cal.EXPECT().UnlogEntry(mock.Anything, ref).Return(tt.outcome, tt.err)
			}

			req := authedRequest(t, http.MethodDelete, fmt.Sprintf("/calendar/days/2026-12-01/entries/%s/worn", tt.entry), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-01")
			req.SetPathValue("entry", tt.entry)
			w := httptest.NewRecorder()

			handler.UnlogDay(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger"))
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
		query      string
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
				outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{Outfits: []service.Outfit{{ID: workID, Name: "Work"}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Upcoming", ">Plan</button>", `hx-post="/calendar/entries"`, ">Build a new outfit</span>"},
			notInBody:  []string{"Wore it"},
		},
		{
			name: "the picker asks for live outfits, least recently worn first",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return(nil, nil)
				outfits.EXPECT().BrowseOutfits(mock.Anything, mock.MatchedBy(func(f service.OutfitFilter) bool {
					return f.Archived != nil && !*f.Archived && f.Sort == service.SortLongestWorn && f.SearchTags && f.AllTags && !f.Active()
				})).Return(service.OutfitBrowse{Outfits: []service.Outfit{{ID: workID, Name: "Work"}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`data-name="Work"`, `hx-get="/calendar/days/2026-12-01/outfits"`},
		},
		{
			name: "past planned entry can be marked worn",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{{ID: entryA, Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayPlanned}}, nil)
				outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{Outfits: []service.Outfit{{ID: workID, Name: "Work"}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Past", "Mark worn", fmt.Sprintf(`hx-post="/calendar/days/2026-12-01/entries/%s/worn"`, entryA)},
		},
		{
			name: "future planned entry cannot be marked worn",
			date: "2030-01-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				future := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
				cal.EXPECT().GetEntries(mock.Anything, future).Return([]service.OutfitDay{{ID: entryA, Day: future, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayPlanned}}, nil)
				cal.EXPECT().ListRange(mock.Anything, future.AddDate(0, 0, -14), future.AddDate(0, 0, -1)).Return(nil, nil)
				outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{Outfits: []service.Outfit{{ID: workID, Name: "Work"}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Planned", fmt.Sprintf(`hx-delete="/calendar/days/2030-01-01/entries/%s"`, entryA)},
			notInBody:  []string{"Mark worn", "/worn"},
		},
		{
			name: "every outfit on the day is listed and not offered again",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{
					{ID: entryA, Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayWorn},
					{ID: entryB, Day: day, OutfitID: uuid.Must(uuid.NewV7()), OutfitName: "Gym", Status: service.OutfitDayWorn},
				}, nil)
				outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{Outfits: []service.Outfit{{ID: workID, Name: "Work"}, {ID: uuid.Must(uuid.NewV7()), Name: "Sofa"}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Tuesday 1 December", ">Wore it</button>", `data-name="Sofa"`, fmt.Sprintf(`hx-delete="/calendar/days/2026-12-01/entries/%s"`, entryB)},
			notInBody:  []string{`data-name="Work"`, "Save swaps", "Add a photo"},
		},
		{
			name:  "panel writes stay in the panel",
			date:  "2026-12-01",
			query: "?panel=1",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{{ID: entryA, Day: day, OutfitID: workID, OutfitName: "Work", Status: service.OutfitDayWorn}}, nil)
				outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{Outfits: []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Sofa"}}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`hx-post="/calendar/entries?panel=1"`, fmt.Sprintf(`hx-delete="/calendar/days/2026-12-01/entries/%s?panel=1"`, entryA)},
		},
		{
			name: "no outfits yet",
			date: "2026-12-01",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return(nil, nil)
				outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"no outfits yet", "/outfits/new?date=2026-12-01"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, _ := setupCalendarTest(t)
			tt.setupMock(cal, outfits)
			outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().SuggestForDay(mock.Anything, mock.Anything, mock.Anything, 3).Return(nil, nil).Maybe()

			req := authedRequest(t, http.MethodGet, "/calendar/days/"+tt.date+"/edit"+tt.query, nil, uuid.Must(uuid.NewV7()))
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
			wantInBody: []string{"Occasions updated", `id="day-2026-12-01"`},
			notInBody:  []string{"Added", `id="day-editor"`},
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
			outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{}, nil).Maybe()
			outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().SuggestForDay(mock.Anything, day, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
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

func TestUnitCalendarHandler_FillEmptyDays(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	day := func(offset int) time.Time { return today.AddDate(0, 0, offset) }
	outfitID := uuid.Must(uuid.NewV7())
	weekStart, weekEnd := day(1), day(7)
	monthStart, monthEnd := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	planned := func(offsets ...int) []service.OutfitDay {
		out := make([]service.OutfitDay, len(offsets))
		for i, o := range offsets {
			out[i] = service.OutfitDay{Day: day(o), OutfitName: "Work"}
		}
		return out
	}

	tests := []struct {
		name       string
		target     string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockOutfitService, *mocks.MockCalendarForecaster)
		wantStatus int
		wantHeader string
		wantInBody []string
	}{
		{
			name:   "fills the empty days left in the month",
			target: "/calendar/fill?month=2026-12",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, monthStart, monthEnd).Return(planned(-3, 2, 2), nil)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				for _, offset := range []int{1, 3, 4} {
					outfits.EXPECT().ListNotWornLately(mock.Anything, mock.MatchedBy(func(in service.NotWornLatelyInput) bool {
						return in.Day.Equal(day(offset)) && in.Cutoff.Equal(today.AddDate(0, 0, -service.NotWornDays))
					})).Return([]service.Outfit{{ID: outfitID, Name: "Never Worn"}}, nil)
				}
				cal.EXPECT().SetOutfitDay(mock.Anything, day(1), today, outfitID).Return(service.OutfitDay{}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: "calendar-day-changed, calendar-days-filled",
			wantInBody: []string{"Planned 1 empty days"},
		},
		{
			name:   "asks for each day of the week so an away outfit waits for a later day",
			target: "/calendar/fill?view=week&date=2026-12-28",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, weekStart, weekEnd).Return(planned(3, 4, 5, 6, 7), nil)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				away, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
				outfits.EXPECT().ListNotWornLately(mock.Anything, mock.MatchedBy(func(in service.NotWornLatelyInput) bool { return in.Day.Equal(day(1)) })).
					Return([]service.Outfit{{ID: other}}, nil)
				outfits.EXPECT().ListNotWornLately(mock.Anything, mock.MatchedBy(func(in service.NotWornLatelyInput) bool { return in.Day.Equal(day(2)) })).
					Return([]service.Outfit{{ID: other}, {ID: away}}, nil)
				cal.EXPECT().SetOutfitDay(mock.Anything, day(1), today, other).Return(service.OutfitDay{}, nil)
				cal.EXPECT().SetOutfitDay(mock.Anything, day(2), today, away).Return(service.OutfitDay{}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: "calendar-day-changed, calendar-days-filled",
			wantInBody: []string{"Planned 2 empty days"},
		},
		{
			name:   "no empty days to fill",
			target: "/calendar/fill?view=week&date=2026-12-28",
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockOutfitService, _ *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, weekStart, weekEnd).Return(planned(1, 2, 3, 4, 5, 6, 7), nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No empty days to fill"},
		},
		{
			name:   "a past week has nothing to fill",
			target: "/calendar/fill?view=week&date=2026-12-14",
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockOutfitService, _ *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No empty days to fill"},
		},
		{
			name:   "no outfits to fill with",
			target: "/calendar/fill?view=week&date=2026-12-28",
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, weekStart, weekEnd).Return(nil, nil)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything).Return(nil, nil).Times(7)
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
			req := authedRequest(t, http.MethodPost, tt.target, nil, uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))

			w := httptest.NewRecorder()
			handler.FillEmptyDays(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantHeader, w.Header().Get("HX-Trigger"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_FillEmptyDaysUsesEachDaysSeason(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 2, 25, 0, 0, 0, 0, time.UTC)
	date := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	lateFeb := []time.Time{date(time.February, 26), date(time.February, 27), date(time.February, 28)}
	earlyMar := date(time.March, 1)

	tests := []struct {
		name    string
		home    *service.Location
		wantFeb string
		wantMar string
	}{
		{name: "northern home goes from winter to spring", home: &service.Location{Name: "London", Latitude: 51.5}, wantFeb: service.SeasonWinter, wantMar: service.SeasonSpring},
		{name: "southern home goes from summer to autumn", home: &service.Location{Name: "Sydney", Latitude: -33.9}, wantFeb: service.SeasonSummer, wantMar: service.SeasonAutumn},
		{name: "no home location filters no season", wantFeb: "", wantMar: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			cal.EXPECT().ListRange(mock.Anything, date(time.February, 23), earlyMar).Return(nil, nil)
			weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{Location: tt.home}, nil)
			for _, d := range lateFeb {
				outfits.EXPECT().ListNotWornLately(mock.Anything, mock.MatchedBy(func(in service.NotWornLatelyInput) bool {
					return in.Day.Equal(d) && in.Season == tt.wantFeb
				})).Return(nil, nil).Once()
			}
			marOutfit := uuid.Must(uuid.NewV7())
			outfits.EXPECT().ListNotWornLately(mock.Anything, mock.MatchedBy(func(in service.NotWornLatelyInput) bool {
				return in.Day.Equal(earlyMar) && in.Season == tt.wantMar
			})).Return([]service.Outfit{{ID: marOutfit}}, nil).Once()
			cal.EXPECT().SetOutfitDay(mock.Anything, earlyMar, today, marOutfit).Return(service.OutfitDay{}, nil)
			req := authedRequest(t, http.MethodPost, "/calendar/fill?view=week&date=2026-02-23", nil, uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))

			w := httptest.NewRecorder()
			handler.FillEmptyDays(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Body.String(), "Planned 1 empty days")
		})
	}
}

func allowWeekTries(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
	cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
	outfits.EXPECT().WeekTries(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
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

func plannedDays(today time.Time, n int) []service.OutfitDay {
	days := make([]service.OutfitDay, n)
	for i := range days {
		days[i] = service.OutfitDay{Day: today.AddDate(0, 0, i+1), OutfitName: "Work"}
	}
	return days
}

func anyRange(cal *mocks.MockCalendarService) {
	cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
}
