package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWeatherHandler_ShowToday(t *testing.T) {
	t.Parallel()

	london := &service.Location{Name: "London, England, United Kingdom"}

	tests := []struct {
		name          string
		report        service.WeatherReport
		err           error
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name:       "today's weather",
			report:     service.WeatherReport{Location: london, Weather: &service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.9, PrecipChance: 45}},
			wantInBody: []string{"🌧️", "Rain, 7–10°C", "45% rain", "London, England, United Kingdom", `href="/settings"`},
		},
		{
			name:          "dry day hides rain chance",
			report:        service.WeatherReport{Location: london, Weather: &service.Weather{Code: 0, TempMin: 12, TempMax: 20}},
			wantInBody:    []string{"Clear, 12–20°C"},
			wantNotInBody: []string{"% rain"},
		},
		{
			name:       "no location prompts settings",
			wantInBody: []string{"Set your location", `href="/settings"`},
		},
		{
			name:       "forecast unavailable",
			report:     service.WeatherReport{Location: london},
			wantInBody: []string{"Weather unavailable right now"},
		},
		{
			name:       "settings lookup error degrades to notice",
			err:        assert.AnError,
			wantInBody: []string{"Weather unavailable right now"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockWeatherReporter(t)
			svc.EXPECT().Today(mock.Anything).Return(tt.report, tt.err)
			handler := handlers.NewWeatherHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			w := httptest.NewRecorder()
			handler.ShowToday(w, authedRequest(t, http.MethodGet, "/weather/today", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			assert.Contains(t, body, `id="weather-badge"`)
			for _, s := range tt.wantInBody {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, body, s)
			}
		})
	}
}
