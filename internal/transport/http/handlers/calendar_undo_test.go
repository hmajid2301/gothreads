package handlers_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_PlanAheadEntryChange(t *testing.T) {
	t.Parallel()

	today := utcToday()
	offWeek := today.AddDate(0, 0, 10)
	date := offWeek.Format(time.DateOnly)
	work := uuid.Must(uuid.NewV7())
	entryID := uuid.Must(uuid.NewV7())
	planned := service.OutfitDay{ID: entryID, Day: offWeek, OutfitID: work, OutfitName: "Work", Status: service.OutfitDayPlanned}
	planEvents := map[string]map[string]string{
		"calendar-day-changed":        {"target": "body"},
		"calendar-plan-ahead-changed": {"target": "body", "date": date},
	}

	tests := []struct {
		name         string
		method       string
		target       string
		path         map[string]string
		body         string
		setupMock    func(*mocks.MockCalendarService)
		call         func(*handlers.CalendarHandler) http.HandlerFunc
		wantStatus   int
		wantEvents   map[string]map[string]string
		wantTrigger  string
		wantRetarget string
		want         []string
		missing      []string
	}{
		{
			name:   "planning the exact date returns the toast and events without an editor swap",
			method: http.MethodPost,
			target: "/calendar/entries?plan_ahead=1",
			body:   fmt.Sprintf(`{"date":%q,"outfit_ids":[%q]}`, date, work),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntries(mock.Anything, offWeek).Return(nil, nil).Once()
				cal.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return in.Append && in.Ref == service.EntryRef{Day: offWeek} && in.OutfitID == work
				})).Return(planned, nil).Once()
			},
			call:       func(h *handlers.CalendarHandler) http.HandlerFunc { return h.AddEntries },
			wantStatus: http.StatusOK,
			wantEvents: planEvents,
			want: []string{
				"Planned Work", ">Undo</button>",
				fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s?panel=1&amp;undo=1&amp;plan_ahead=1"`, date, entryID),
			},
			missing: []string{"day-editor", fmt.Sprintf(`id="day-%s"`, date), "data-day-pane"},
		},
		{
			name:   "undoing the plan removes its exact entry without an editor swap",
			method: http.MethodDelete,
			target: fmt.Sprintf("/calendar/days/%s/entries/%s?panel=1&undo=1&plan_ahead=1", date, entryID),
			path:   map[string]string{"date": date, "entry": entryID.String()},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearEntry(mock.Anything, service.EntryRef{Day: offWeek, ID: entryID}).Return(nil).Once()
			},
			call:       func(h *handlers.CalendarHandler) http.HandlerFunc { return h.ClearDay },
			wantStatus: http.StatusOK,
			wantEvents: planEvents,
			want:       []string{"Outfit removed"},
			missing:    []string{"day-editor", fmt.Sprintf(`id="day-%s"`, date), ">Undo</button>"},
		},
		{
			name:   "clearing the whole date in plan ahead returns the toast and events without a cell swap",
			method: http.MethodDelete,
			target: fmt.Sprintf("/calendar/days/%s?plan_ahead=1", date),
			path:   map[string]string{"date": date},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearOutfitDay(mock.Anything, offWeek).Return(nil).Once()
			},
			call:       func(h *handlers.CalendarHandler) http.HandlerFunc { return h.ClearDay },
			wantStatus: http.StatusOK,
			wantEvents: planEvents,
			want:       []string{"Day cleared"},
			missing:    []string{"day-editor", fmt.Sprintf(`id="day-%s"`, date), "hx-swap-oob=\"outerHTML"},
		},
		{
			name:   "the editor's own undo still refreshes the editor",
			method: http.MethodDelete,
			target: fmt.Sprintf("/calendar/days/%s/entries/%s?panel=1&view=week&undo=1", date, entryID),
			path:   map[string]string{"date": date, "entry": entryID.String()},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearEntry(mock.Anything, service.EntryRef{Day: offWeek, ID: entryID}).Return(nil).Once()
				cal.EXPECT().GetEntries(mock.Anything, offWeek).Return(nil, nil)
			},
			call:        func(h *handlers.CalendarHandler) http.HandlerFunc { return h.ClearDay },
			wantStatus:  http.StatusOK,
			wantTrigger: "calendar-day-changed",
			want:        []string{fmt.Sprintf(`id="day-editor" hx-swap-oob="innerHTML:#day-editor[data-calendar-editor=&#39;%s&#39;]"`, date), "Outfit removed"},
			missing:     []string{"plan_ahead"},
		},
		{
			name:         "plan ahead validation errors stay in the modal",
			method:       http.MethodPost,
			target:       "/calendar/entries?plan_ahead=1",
			body:         fmt.Sprintf(`{"date":%q,"outfit_ids":[]}`, date),
			call:         func(h *handlers.CalendarHandler) http.HandlerFunc { return h.AddEntries },
			wantStatus:   http.StatusBadRequest,
			wantRetarget: "#plan-picker-errors",
			want:         []string{`role="alert"`, "outfit_ids"},
		},
		{
			name:         "editor validation errors stay in the editor",
			method:       http.MethodPost,
			target:       "/calendar/entries?panel=1&view=week",
			body:         fmt.Sprintf(`{"date":%q,"outfit_ids":[]}`, date),
			call:         func(h *handlers.CalendarHandler) http.HandlerFunc { return h.AddEntries },
			wantStatus:   http.StatusBadRequest,
			wantRetarget: "#day-pane-errors",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}
			if tt.wantEvents == nil {
				allowDayPane(outfits, weather)
				cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			}

			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			req := authedRequest(t, tt.method, tt.target, body, uuid.Must(uuid.NewV7()))
			for k, v := range tt.path {
				req.SetPathValue(k, v)
			}
			w := httptest.NewRecorder()
			tt.call(handler)(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			if tt.wantEvents != nil {
				var events map[string]map[string]string
				require.NoError(t, json.Unmarshal([]byte(w.Header().Get("HX-Trigger")), &events))
				assert.Equal(t, tt.wantEvents, events)
			} else {
				assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger"))
			}
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_UndoToasts(t *testing.T) {
	t.Parallel()

	today := utcToday()
	future := today.AddDate(0, 0, 3)
	past := today.AddDate(0, 0, -2)
	work, gym := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	entryID := uuid.Must(uuid.NewV7())
	entry := func(day time.Time, outfit uuid.UUID, status service.OutfitDayStatus) service.OutfitDay {
		return service.OutfitDay{ID: entryID, Day: day, OutfitID: outfit, OutfitName: "Work", Status: status}
	}
	date := func(d time.Time) string { return d.Format(time.DateOnly) }

	tests := []struct {
		name      string
		method    string
		target    string
		path      map[string]string
		body      string
		setupMock func(*mocks.MockCalendarService)
		call      func(*handlers.CalendarHandler) http.HandlerFunc
		want      []string
		missing   []string
	}{
		{
			name:   "planning one outfit can be undone from the board",
			method: http.MethodPost,
			target: "/calendar/entries?view=week",
			body:   fmt.Sprintf(`{"date":%q,"outfit_ids":[%q]}`, date(future), work),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntries(mock.Anything, future).Return(nil, nil).Once()
				cal.EXPECT().SetEntry(mock.Anything, mock.Anything).Return(entry(future, work, service.OutfitDayPlanned), nil)
				cal.EXPECT().GetEntries(mock.Anything, future).Return([]service.OutfitDay{entry(future, work, service.OutfitDayPlanned)}, nil)
			},
			call: func(h *handlers.CalendarHandler) http.HandlerFunc { return h.AddEntries },
			want: []string{"Planned Work", ">Undo</button>", fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s?panel=1&amp;view=week&amp;undo=1"`, date(future), entryID)},
		},
		{
			name:   "logging a past outfit can be undone",
			method: http.MethodPost,
			target: "/calendar/entries?panel=1",
			body:   fmt.Sprintf(`{"date":%q,"outfit_ids":[%q]}`, date(past), work),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntries(mock.Anything, past).Return(nil, nil).Once()
				cal.EXPECT().SetEntry(mock.Anything, mock.Anything).Return(entry(past, work, service.OutfitDayWorn), nil)
				cal.EXPECT().GetEntries(mock.Anything, past).Return([]service.OutfitDay{entry(past, work, service.OutfitDayWorn)}, nil)
			},
			call: func(h *handlers.CalendarHandler) http.HandlerFunc { return h.AddEntries },
			want: []string{"Logged Work as worn", fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s?panel=1&amp;undo=1"`, date(past), entryID)},
		},
		{
			name:   "planning several outfits at once has no undo",
			method: http.MethodPost,
			target: "/calendar/entries?view=week",
			body:   fmt.Sprintf(`{"date":%q,"outfit_ids":[%q,%q]}`, date(future), work, gym),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntries(mock.Anything, future).Return(nil, nil).Once()
				cal.EXPECT().SetEntry(mock.Anything, mock.Anything).Return(entry(future, work, service.OutfitDayPlanned), nil).Once()
				cal.EXPECT().SetEntry(mock.Anything, mock.Anything).Return(entry(future, gym, service.OutfitDayPlanned), nil).Once()
				cal.EXPECT().GetEntries(mock.Anything, future).Return(nil, nil)
			},
			call:    func(h *handlers.CalendarHandler) http.HandlerFunc { return h.AddEntries },
			want:    []string{"Planned 2 outfits"},
			missing: []string{">Undo</button>"},
		},
		{
			name:   "marking an entry as worn can be undone",
			method: http.MethodPost,
			target: fmt.Sprintf("/calendar/days/%s/entries/%s/worn?panel=1&view=week", date(today), entryID),
			path:   map[string]string{"date": date(today), "entry": entryID.String()},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ConfirmEntry(mock.Anything, mock.Anything).Return(entry(today, work, service.OutfitDayWorn), nil)
				cal.EXPECT().GetEntries(mock.Anything, today).Return([]service.OutfitDay{entry(today, work, service.OutfitDayWorn)}, nil)
			},
			call: func(h *handlers.CalendarHandler) http.HandlerFunc { return h.ConfirmDay },
			want: []string{"Logged Work as worn", fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s/worn?panel=1&amp;view=week&amp;undo=1"`, date(today), entryID)},
		},
		{
			name:   "wearing today's plan from home can be undone",
			method: http.MethodPost,
			target: fmt.Sprintf("/calendar/days/%s/worn", date(today)),
			path:   map[string]string{"date": date(today)},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ConfirmOutfitDay(mock.Anything, today, mock.Anything).Return(entry(today, work, service.OutfitDayWorn), nil)
			},
			call: func(h *handlers.CalendarHandler) http.HandlerFunc { return h.ConfirmDay },
			want: []string{"Logged Work as worn", fmt.Sprintf(`hx-delete="/calendar/days/%s/entries/%s/worn"`, date(today), entryID)},
		},
		{
			name:   "undoing a plan refreshes the drawer out of band",
			method: http.MethodDelete,
			target: fmt.Sprintf("/calendar/days/%s/entries/%s?panel=1&view=week&undo=1", date(future), entryID),
			path:   map[string]string{"date": date(future), "entry": entryID.String()},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().ClearEntry(mock.Anything, service.EntryRef{Day: future, ID: entryID}).Return(nil)
				cal.EXPECT().GetEntries(mock.Anything, future).Return(nil, nil)
			},
			call:    func(h *handlers.CalendarHandler) http.HandlerFunc { return h.ClearDay },
			want:    []string{fmt.Sprintf(`id="day-editor" hx-swap-oob="innerHTML:#day-editor[data-calendar-editor=&#39;%s&#39;]"`, date(future)), fmt.Sprintf(`id="day-%s" hx-swap-oob="true"`, date(future)), "Outfit removed"},
			missing: []string{">Undo</button>"},
		},
		{
			name:   "undoing a wear puts the plan back and refreshes the drawer",
			method: http.MethodDelete,
			target: fmt.Sprintf("/calendar/days/%s/entries/%s/worn?panel=1&view=week&undo=1", date(today), entryID),
			path:   map[string]string{"date": date(today), "entry": entryID.String()},
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().UnlogEntry(mock.Anything, service.EntryRef{Day: today, ID: entryID}).Return(service.UnlogBackToPlanned, nil)
				cal.EXPECT().GetEntries(mock.Anything, today).Return([]service.OutfitDay{entry(today, work, service.OutfitDayPlanned)}, nil)
			},
			call: func(h *handlers.CalendarHandler) http.HandlerFunc { return h.UnlogDay },
			want: []string{fmt.Sprintf(`id="day-editor" hx-swap-oob="innerHTML:#day-editor[data-calendar-editor=&#39;%s&#39;]"`, date(today)), fmt.Sprintf(`id="day-%s" hx-swap-oob="true"`, date(today)), "Back to planned"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			tt.setupMock(cal)
			allowDayPane(outfits, weather)
			cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()

			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			req := authedRequest(t, tt.method, tt.target, body, uuid.Must(uuid.NewV7()))
			for k, v := range tt.path {
				req.SetPathValue(k, v)
			}
			w := httptest.NewRecorder()
			tt.call(handler)(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, "calendar-day-changed", w.Header().Get("HX-Trigger"))
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
