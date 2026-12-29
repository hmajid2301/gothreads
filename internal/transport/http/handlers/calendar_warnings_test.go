package handlers_test

import (
	"fmt"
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
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_ShowWarnings(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	from, to := today.AddDate(0, 0, -2), today.AddDate(0, 0, 6)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops"}
	washing := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee", Category: "Tops", InWash: true}
	day := func(offset int, status service.OutfitDayStatus, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, offset), Status: status, Items: items}
	}
	days := []service.OutfitDay{
		day(-2, service.OutfitDayWorn, tee),
		day(-1, service.OutfitDayWorn, tee),
		day(0, service.OutfitDayWorn, tee),
		day(1, service.OutfitDayPlanned, tee, washing),
		day(3, service.OutfitDayPlanned, tee),
	}
	forecast := map[string]service.Weather{"2026-12-31": {TempMin: -3, TempMax: 2}}

	tests := []struct {
		name       string
		query      string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockCalendarForecaster)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:  "fills every day from today with the full set of problems",
			query: fmt.Sprintf("from=%s&to=%s&view=week", from.Format(time.DateOnly), to.Format(time.DateOnly)),
			setupMock: func(cal *mocks.MockCalendarService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, from.AddDate(0, 0, -14), to).Return(days, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(forecast, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="day-warnings-2026-12-28" hx-swap-oob="true"`, `id="day-warnings-2027-01-03" hx-swap-oob="true"`,
				"2 problems with this plan: Grey Tee in the wash · White Crew Tee 4 days running",
				"1 problem with this plan: 2°C and no outer layer", "bg-accent text-ink", "lg:hidden",
			},
			notInBody: []string{`id="day-warnings-2026-12-27"`},
		},
		{
			name:  "month cells get the compact chip and still work without a forecast",
			query: fmt.Sprintf("from=%s&to=%s", from.Format(time.DateOnly), to.Format(time.DateOnly)),
			setupMock: func(cal *mocks.MockCalendarService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, from.AddDate(0, 0, -14), to).Return(days, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Grey Tee in the wash", "md:inline-flex", `class="contents"`},
			notInBody:  []string{"no outer layer", "lg:hidden"},
		},
		{
			name:  "listing days fails",
			query: fmt.Sprintf("from=%s&to=%s", from.Format(time.DateOnly), to.Format(time.DateOnly)),
			setupMock: func(cal *mocks.MockCalendarService, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
		{name: "bad range", query: "from=2026-12-28&to=2026-12-01", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid range"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, weather := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal, weather)
			}
			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/calendar/warnings?%s", tt.query), nil, uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(9*time.Hour)))
			w := httptest.NewRecorder()

			handler.ShowWarnings(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			body := w.Body.String()
			for _, s := range tt.wantInBody {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, body, s)
			}
			if tt.wantStatus == http.StatusOK {
				assert.Equal(t, 7, strings.Count(body, `hx-swap-oob="true"`))
			}
		})
	}
}
