package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitSettingsHandler_ShowSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		settings   service.Settings
		err        error
		wantStatus int
		wantInBody []string
	}{
		{
			name:       "saved location",
			settings:   service.Settings{Location: &service.Location{Name: "London, England, United Kingdom"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"London, England, United Kingdom", `hx-delete="/settings/location"`, `hx-put="/settings/location"`},
		},
		{
			name:       "no location",
			wantStatus: http.StatusOK,
			wantInBody: []string{"No location set"},
		},
		{
			name:       "service error",
			err:        assert.AnError,
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupSettingsTest(t)
			svc.EXPECT().GetSettings(mock.Anything).Return(tt.settings, tt.err)

			w := httptest.NewRecorder()
			handler.ShowSettings(w, authedRequest(t, http.MethodGet, "/settings", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSettingsHandler_SetLocation(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	london := service.Location{Name: "London, England, United Kingdom", Latitude: 51.5, Longitude: -0.12}

	tests := []struct {
		name       string
		body       string
		setupMock  func(*mocks.MockSettingsService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "saves geocoded location",
			body: `{"location":"London"}`,
			setupMock: func(s *mocks.MockSettingsService) {
				s.EXPECT().SetLocation(mock.Anything, userID, "London").Return(london, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="weather-location"`, "London, England, United Kingdom", "Location saved"},
		},
		{
			name:       "missing location",
			body:       `{"location":""}`,
			setupMock:  func(*mocks.MockSettingsService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid json",
			body:       `{`,
			setupMock:  func(*mocks.MockSettingsService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "place not found",
			body: `{"location":"Nowhereville"}`,
			setupMock: func(s *mocks.MockSettingsService) {
				s.EXPECT().SetLocation(mock.Anything, userID, "Nowhereville").Return(service.Location{}, service.ErrLocationNotFound)
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantInBody: []string{"couldn&#39;t find that place"},
		},
		{
			name: "geocoder down",
			body: `{"location":"London"}`,
			setupMock: func(s *mocks.MockSettingsService) {
				s.EXPECT().SetLocation(mock.Anything, userID, "London").Return(service.Location{}, assert.AnError)
			},
			wantStatus: http.StatusBadGateway,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupSettingsTest(t)
			tt.setupMock(svc)

			w := httptest.NewRecorder()
			handler.SetLocation(w, authedRequest(t, http.MethodPut, "/settings/location", strings.NewReader(tt.body), userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSettingsHandler_ClearLocation(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantInBody string
	}{
		{name: "clears", wantStatus: http.StatusOK, wantInBody: "No location set"},
		{name: "store error", err: assert.AnError, wantStatus: http.StatusInternalServerError, wantInBody: "Failed to clear location"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupSettingsTest(t)
			svc.EXPECT().ClearLocation(mock.Anything, userID).Return(tt.err)

			w := httptest.NewRecorder()
			handler.ClearLocation(w, authedRequest(t, http.MethodDelete, "/settings/location", nil, userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func setupSettingsTest(t *testing.T) (*handlers.SettingsHandler, *mocks.MockSettingsService) {
	t.Helper()

	svc := mocks.NewMockSettingsService(t)
	return handlers.NewSettingsHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc), svc
}
