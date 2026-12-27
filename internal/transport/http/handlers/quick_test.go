package handlers_test

import (
	"errors"
	"fmt"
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
	servicemocks "gothreads/internal/service/mocks"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitQuickHandler_ShowQuick(t *testing.T) {
	t.Parallel()

	today := quickToday()
	oxford := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: uuid.Must(uuid.NewV7()), OutfitName: "Oxford and Chinos", Status: service.OutfitDayPlanned}
	worn := oxford
	worn.Status = service.OutfitDayWorn
	flannel := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Flannel Weekend"}
	denim := service.OutfitDay{Day: today.AddDate(0, 0, -2), OutfitID: uuid.Must(uuid.NewV7()), OutfitName: "Denim Jacket Layers", Status: service.OutfitDayWorn}

	tests := []struct {
		name     string
		entries  []service.OutfitDay
		notWorn  []service.Outfit
		recent   []service.OutfitDay
		want     []string
		notWant  []string
		wantCode int
	}{
		{
			name:    "shows the plan, the alternative and recent outfits",
			entries: []service.OutfitDay{oxford},
			notWorn: []service.Outfit{flannel},
			recent:  []service.OutfitDay{denim},
			want: []string{
				`id="quick-log"`, "Wear it", "Oxford and Chinos", "Flannel Weekend", "Again", "Denim Jacket Layers",
				`hx-post="/quick/wear"`, oxford.OutfitID.String(), `href="/outfits/new"`, "Pick pieces",
			},
			notWant:  []string{"Logged today"},
			wantCode: http.StatusOK,
		},
		{
			name:     "already logged today shows the state",
			entries:  []service.OutfitDay{worn},
			want:     []string{"Logged today", "Oxford and Chinos", "Log another"},
			notWant:  []string{"Wear it"},
			wantCode: http.StatusOK,
		},
		{
			name:     "no outfits yet still offers the builder",
			want:     []string{"Pick pieces", `href="/outfits/new"`},
			notWant:  []string{"Wear it", "Again"},
			wantCode: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := newQuickHandler(t)
			m.calendar.EXPECT().GetEntries(mock.Anything, today).Return(tt.entries, nil)
			m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
			m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: today.AddDate(0, 0, -service.NotWornDays), Limit: 20, Day: today}).Return(tt.notWorn, nil)
			m.calendar.EXPECT().ListRange(mock.Anything, today.AddDate(0, 0, -60), today.AddDate(0, 0, -1)).Return(tt.recent, nil)
			w := httptest.NewRecorder()

			handler.ShowQuick(w, authedRequest(t, http.MethodGet, "/quick", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantCode, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitQuickHandler_ShowQuickFailsWithoutEntries(t *testing.T) {
	t.Parallel()

	handler, m := newQuickHandler(t)
	m.calendar.EXPECT().GetEntries(mock.Anything, quickToday()).Return(nil, errors.New("boom"))
	w := httptest.NewRecorder()

	handler.ShowQuick(w, authedRequest(t, http.MethodGet, "/quick", nil, uuid.Must(uuid.NewV7())))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestUnitQuickHandler_Wear(t *testing.T) {
	t.Parallel()

	today := quickToday()
	outfitID := uuid.Must(uuid.NewV7())
	entry := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: outfitID, OutfitName: "Oxford and Chinos", Status: service.OutfitDayWorn}

	tests := []struct {
		name         string
		body         string
		result       service.WearTodayResult
		err          error
		callService  bool
		wantCode     int
		wantRetarget string
		want         []string
		notWant      []string
	}{
		{
			name:        "logs and offers undo",
			body:        fmt.Sprintf(`{"outfit_id":%q}`, outfitID),
			result:      service.WearTodayResult{Entry: entry},
			callService: true,
			wantCode:    http.StatusOK,
			want:        []string{`id="quick-log"`, "Logged Oxford and Chinos", `hx-post="/quick/undo"`, entry.ID.String(), `date&#34;:&#34;2026-12-26`},
		},
		{
			name:        "already worn shows the state without undo",
			body:        fmt.Sprintf(`{"outfit_id":%q}`, outfitID),
			result:      service.WearTodayResult{Entry: entry},
			err:         service.ErrAlreadyWorn,
			callService: true,
			wantCode:    http.StatusOK,
			want:        []string{"Already logged today", "Oxford and Chinos"},
			notWant:     []string{`hx-post="/quick/undo"`},
		},
		{
			name:        "unknown outfit is not found",
			body:        fmt.Sprintf(`{"outfit_id":%q}`, outfitID),
			err:         service.ErrOutfitNotFound,
			callService: true,
			wantCode:    http.StatusNotFound,
			want:        []string{"Outfit not found"},
		},
		{
			name:        "service errors are a 500",
			body:        fmt.Sprintf(`{"outfit_id":%q}`, outfitID),
			err:         errors.New("boom"),
			callService: true,
			wantCode:    http.StatusInternalServerError,
		},
		{
			name:         "invalid outfit id renders form errors",
			body:         `{"outfit_id":"nope"}`,
			wantCode:     http.StatusBadRequest,
			wantRetarget: "#quick-errors",
			want:         []string{"outfit_id"},
		},
		{
			name:     "malformed body is a bad request",
			body:     `{`,
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := newQuickHandler(t)
			if tt.callService {
				m.calendar.EXPECT().WearToday(mock.Anything, service.WearTodayInput{Day: today, OutfitID: outfitID}).Return(tt.result, tt.err)
			}
			w := httptest.NewRecorder()

			handler.Wear(w, authedRequest(t, http.MethodPost, "/quick/wear", strings.NewReader(tt.body), uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantCode, w.Code)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitQuickHandler_WearWithKey(t *testing.T) {
	t.Parallel()

	today := quickToday()
	outfitID := uuid.Must(uuid.NewV7())
	key := uuid.Must(uuid.NewV4())
	body := fmt.Sprintf(`{"outfit_id":%q}`, outfitID)
	entry := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: outfitID, OutfitName: "Oxford and Chinos", Status: service.OutfitDayWorn}

	tests := []struct {
		name     string
		key      string
		queuedAt string
		wearErr  error
		wantDay  time.Time
		wantKey  uuid.UUID
		wantCode int
		want     []string
	}{
		{name: "the key goes to the wear write", key: key.String(), wantDay: today, wantKey: key, wantCode: http.StatusOK, want: []string{"Logged Oxford and Chinos"}},
		{name: "a replayed key shows today's state", key: key.String(), wearErr: service.ErrRequestReplayed, wantCode: http.StatusOK, want: []string{`id="quick-log"`, "Already logged"}},
		{name: "a malformed key is a bad request", key: "nope", wantCode: http.StatusBadRequest, want: []string{"Invalid request"}},
		{name: "the nil UUID key is a bad request", key: uuid.Nil.String(), wantCode: http.StatusBadRequest, want: []string{"Invalid request"}},
		{name: "queued last night logs on that day", key: key.String(), queuedAt: "2026-12-25T21:00:00.000Z", wantDay: today.AddDate(0, 0, -1), wantKey: key, wantCode: http.StatusOK},
		{name: "queued with the device clock ahead logs today", key: key.String(), queuedAt: "2026-12-27T10:00:00Z", wantDay: today, wantKey: key, wantCode: http.StatusOK},
		{name: "a queued time without a key is ignored", queuedAt: "2026-12-25T21:00:00.000Z", wantDay: today, wantCode: http.StatusOK},
		{name: "queued over a week ago is too old", key: key.String(), queuedAt: "2026-12-19T09:29:00Z", wantCode: http.StatusBadRequest, want: []string{"Too old to log"}},
		{name: "a malformed queued time is a bad request", key: key.String(), queuedAt: "last night", wantCode: http.StatusBadRequest, want: []string{"Invalid request"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := newQuickHandler(t)
			switch {
			case tt.wearErr != nil:
				m.calendar.EXPECT().WearToday(mock.Anything, service.WearTodayInput{Day: today, OutfitID: outfitID, Key: key}).Return(service.WearTodayResult{}, tt.wearErr)
				expectQuickView(m, today)
			case !tt.wantDay.IsZero():
				logged := entry
				logged.Day = tt.wantDay
				m.calendar.EXPECT().WearToday(mock.Anything, service.WearTodayInput{Day: tt.wantDay, OutfitID: outfitID, Key: tt.wantKey}).Return(service.WearTodayResult{Entry: logged}, nil)
			}
			req := authedRequest(t, http.MethodPost, "/quick/wear", strings.NewReader(body), uuid.Must(uuid.NewV7()))
			if tt.key != "" {
				req.Header.Set("Idempotency-Key", tt.key)
			}
			if tt.queuedAt != "" {
				req.Header.Set("X-Queued-At", tt.queuedAt)
			}
			w := httptest.NewRecorder()

			handler.Wear(w, req)

			assert.Equal(t, tt.wantCode, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitQuickHandler_Queued(t *testing.T) {
	t.Parallel()

	handler, _ := newQuickHandler(t)
	w := httptest.NewRecorder()

	handler.Queued(w, authedRequest(t, http.MethodGet, "/quick/queued", nil, uuid.Must(uuid.NewV7())))

	assert.Equal(t, http.StatusOK, w.Code)
	for _, s := range []string{`id="quick-log"`, "Logged offline · will sync", `href="/quick"`} {
		assert.Contains(t, w.Body.String(), s)
	}
}

func TestUnitQuickHandler_Undo(t *testing.T) {
	t.Parallel()

	today := quickToday()
	ref := service.EntryRef{Day: today, ID: uuid.Must(uuid.NewV7())}
	body := fmt.Sprintf(`{"entry_id":%q,"date":%q}`, ref.ID, today.Format(time.DateOnly))

	tests := []struct {
		name         string
		body         string
		outcome      service.UnlogOutcome
		err          error
		callService  bool
		wantCode     int
		wantRetarget string
		want         []string
	}{
		{name: "removes the entry and shows the tiles again", body: body, outcome: service.UnlogRemoved, callService: true, wantCode: http.StatusOK, want: []string{`id="quick-log"`, "Undone", "Pick pieces"}},
		{name: "a logged plan goes back to planned", body: body, outcome: service.UnlogBackToPlanned, callService: true, wantCode: http.StatusOK, want: []string{"Back to planned"}},
		{name: "a missing entry is not found", body: body, err: service.ErrOutfitDayNotFound, callService: true, wantCode: http.StatusNotFound, want: []string{"Nothing to undo"}},
		{name: "an entry that is no longer worn is not found", body: body, err: service.ErrOutfitDayNotWorn, callService: true, wantCode: http.StatusNotFound, want: []string{"Nothing to undo"}},
		{name: "service errors are a 500", body: body, err: errors.New("boom"), callService: true, wantCode: http.StatusInternalServerError},
		{name: "invalid date renders form errors", body: fmt.Sprintf(`{"entry_id":%q,"date":"soon"}`, ref.ID), wantCode: http.StatusBadRequest, wantRetarget: "#quick-errors", want: []string{"date"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := newQuickHandler(t)
			if tt.callService {
				m.calendar.EXPECT().UnlogEntry(mock.Anything, ref).Return(tt.outcome, tt.err)
			}
			if tt.callService && tt.err == nil {
				expectQuickView(m, today)
			}
			w := httptest.NewRecorder()

			handler.Undo(w, authedRequest(t, http.MethodPost, "/quick/undo", strings.NewReader(tt.body), uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantCode, w.Code)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

type quickMocks struct {
	calendar *mocks.MockQuickCalendar
	outfits  *mocks.MockQuickOutfits
	weather  *servicemocks.MockTodayWeather
}

func quickToday() time.Time {
	return time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
}

func newQuickHandler(t *testing.T) (*handlers.QuickHandler, quickMocks) {
	t.Helper()

	m := quickMocks{
		calendar: mocks.NewMockQuickCalendar(t),
		outfits:  mocks.NewMockQuickOutfits(t),
		weather:  servicemocks.NewMockTodayWeather(t),
	}
	handler := handlers.NewQuickHandler(handlers.NewQuickHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Calendar: m.calendar,
		Outfits:  m.outfits,
		Weather:  m.weather,
		Validate: httptransport.NewRequestValidator(),
		Now:      func() time.Time { return time.Date(2026, 12, 26, 9, 30, 0, 0, time.UTC) },
	})
	return handler, m
}

func expectQuickView(m quickMocks, today time.Time) {
	m.calendar.EXPECT().GetEntries(mock.Anything, today).Return(nil, nil)
	m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
	m.outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything).Return(nil, nil)
	m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
}
