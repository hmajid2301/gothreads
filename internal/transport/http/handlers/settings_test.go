package handlers_test

import (
	"encoding/json"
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
	"github.com/stretchr/testify/require"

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
			wantInBody: []string{"No location set", `href="/settings/export"`, `hx-boost="false"`, "download", "Download my data"},
		},
		{
			name:       "laundry threshold",
			settings:   service.Settings{LaundryThreshold: 7},
			wantStatus: http.StatusOK,
			wantInBody: []string{`hx-put="/settings/laundry-threshold"`, `name="laundry_threshold"`, `value="7"`, `min="1"`, `max="30"`},
		},
		{
			name:       "danger zone asks for the account email",
			settings:   service.Settings{AccountEmail: "me@example.com"},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Danger zone", `hx-post="/account/delete"`, "me@example.com", "fresh, empty account"},
		},
		{
			name:       "danger zone asks for DELETE without an email",
			wantStatus: http.StatusOK,
			wantInBody: []string{"&#34;phrase&#34;:&#34;DELETE&#34;"},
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

func TestUnitSettingsHandler_SetLaundryThreshold(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		body       string
		saves      int
		saveErr    error
		wantStatus int
		wantInBody []string
	}{
		{
			name:       "saves",
			body:       `{"laundry_threshold":"12"}`,
			saves:      12,
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="laundry-threshold"`, `value="12"`, "Laundry threshold saved"},
		},
		{name: "minimum", body: `{"laundry_threshold":"1"}`, saves: 1, wantStatus: http.StatusOK},
		{name: "maximum", body: `{"laundry_threshold":"30"}`, saves: 30, wantStatus: http.StatusOK},
		{name: "zero", body: `{"laundry_threshold":"0"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"between 1 and 30"}},
		{name: "too high", body: `{"laundry_threshold":"31"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"between 1 and 30"}},
		{name: "not a number", body: `{"laundry_threshold":"five"}`, wantStatus: http.StatusBadRequest},
		{name: "negative", body: `{"laundry_threshold":"-3"}`, wantStatus: http.StatusBadRequest},
		{name: "missing", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "invalid json", body: `{`, wantStatus: http.StatusBadRequest},
		{
			name:       "store error",
			body:       `{"laundry_threshold":"6"}`,
			saves:      6,
			saveErr:    assert.AnError,
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save laundry threshold"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupSettingsTest(t)
			if tt.saves != 0 {
				svc.EXPECT().SetLaundryThreshold(mock.Anything, tt.saves).Return(tt.saveErr)
			}

			w := httptest.NewRecorder()
			handler.SetLaundryThreshold(w, authedRequest(t, http.MethodPut, "/settings/laundry-threshold", strings.NewReader(tt.body), uuid.Must(uuid.NewV7())))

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

func TestUnitSettingsHandler_Export(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	exportedAt := time.Date(2026, 12, 9, 22, 30, 0, 0, time.UTC)
	export := service.Export{
		Version:    1,
		ExportedAt: exportedAt,
		User:       service.ExportUser{Email: "me@example.com", Name: "Me"},
		Items:      []service.ExportItem{{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}},
	}

	t.Run("downloads the export as a json attachment", func(t *testing.T) {
		t.Parallel()

		handler, _, exporter := setupSettingsExportTest(t)
		exporter.EXPECT().Export(mock.Anything).Return(export, nil)

		w := httptest.NewRecorder()
		handler.Export(w, authedRequest(t, http.MethodGet, "/settings/export", nil, userID))

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
		assert.Equal(t, `attachment; filename="gothreads-export-2026-12-09.json"`, w.Header().Get("Content-Disposition"))
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))

		var got map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.EqualValues(t, 1, got["version"])
		assert.Equal(t, "me@example.com", got["user"].(map[string]any)["email"])
		assert.Len(t, got["items"], 1)
	})

	t.Run("export error returns 500", func(t *testing.T) {
		t.Parallel()

		handler, _, exporter := setupSettingsExportTest(t)
		exporter.EXPECT().Export(mock.Anything).Return(service.Export{}, assert.AnError)

		w := httptest.NewRecorder()
		handler.Export(w, authedRequest(t, http.MethodGet, "/settings/export", nil, userID))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Empty(t, w.Header().Get("Content-Disposition"))
	})
}

func TestUnitSettingsHandler_DeleteAccount(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		body         string
		deleteErr    error
		callsDelete  bool
		wantStatus   int
		wantRedirect string
		wantInBody   string
	}{
		{
			name:         "deletes and ends the session",
			body:         `{"confirm":"me@example.com"}`,
			callsDelete:  true,
			wantStatus:   http.StatusNoContent,
			wantRedirect: "https://issuer.example.com/end",
		},
		{
			name:        "mismatch keeps the account",
			body:        `{"confirm":"nope"}`,
			deleteErr:   service.ErrConfirmMismatch,
			callsDelete: true,
			wantStatus:  http.StatusUnprocessableEntity,
			wantInBody:  "was not deleted",
		},
		{
			name:        "store failure",
			body:        `{"confirm":"me@example.com"}`,
			deleteErr:   assert.AnError,
			callsDelete: true,
			wantStatus:  http.StatusInternalServerError,
			wantInBody:  "Couldn&#39;t delete your account",
		},
		{name: "missing confirm", body: `{"confirm":""}`, wantStatus: http.StatusBadRequest, wantInBody: "Confirm is required"},
		{name: "invalid json", body: `{`, wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupSettingsDeleteTest(t)
			if tt.callsDelete {
				returned := userID
				if tt.deleteErr != nil {
					returned = uuid.Nil
				}
				env.deleter.EXPECT().Delete(mock.Anything, mock.Anything).Return(returned, tt.deleteErr)
			}
			if tt.wantRedirect != "" {
				env.sessions.EXPECT().EndSession(mock.Anything, mock.Anything).Return(tt.wantRedirect)
			}

			w := httptest.NewRecorder()
			env.handler.DeleteAccount(w, authedRequest(t, http.MethodPost, "/account/delete", strings.NewReader(tt.body), userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func setupSettingsTest(t *testing.T) (*handlers.SettingsHandler, *mocks.MockSettingsService) {
	t.Helper()

	handler, svc, _ := setupSettingsExportTest(t)
	return handler, svc
}

func setupSettingsExportTest(t *testing.T) (*handlers.SettingsHandler, *mocks.MockSettingsService, *mocks.MockAccountExporter) {
	t.Helper()

	svc := mocks.NewMockSettingsService(t)
	exporter := mocks.NewMockAccountExporter(t)
	handler := handlers.NewSettingsHandler(handlers.NewSettingsHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Settings: svc,
		Exporter: exporter,
	})
	return handler, svc, exporter
}

type settingsDeleteEnv struct {
	handler  *handlers.SettingsHandler
	deleter  *mocks.MockAccountDeleter
	sessions *mocks.MockSessionEnder
}

func setupSettingsDeleteTest(t *testing.T) settingsDeleteEnv {
	t.Helper()

	env := settingsDeleteEnv{deleter: mocks.NewMockAccountDeleter(t), sessions: mocks.NewMockSessionEnder(t)}
	env.handler = handlers.NewSettingsHandler(handlers.NewSettingsHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Settings: mocks.NewMockSettingsService(t),
		Exporter: mocks.NewMockAccountExporter(t),
		Deleter:  env.deleter,
		Sessions: env.sessions,
	})
	return env
}
