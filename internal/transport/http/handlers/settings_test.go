package handlers_test

import (
	"archive/zip"
	"bytes"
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

	pastTime := time.Now().Add(-time.Hour)

	tests := []struct {
		name       string
		settings   service.Settings
		err        error
		links      []service.ShareLink
		occasions  []service.Occasion
		colours    []service.ColourOverride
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
			wantInBody: []string{"No location set", `href="/settings/export"`, `hx-boost="false"`, "download", "Download (zip with photos)"},
		},
		{
			name:       "laundry thresholds",
			settings:   service.Settings{Laundry: service.LaundryThresholds{Default: 7, ByCategory: map[string]int{"Bottoms": 12}}},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`hx-put="/settings/laundry-threshold"`, `name="laundry_threshold"`, `x-model.number="wears"`, `&#34;wears&#34;:7`, `min="1"`, `max="30"`,
				`name="laundry_threshold_bottoms" value="12" placeholder="Default (7)"`, `name="laundry_threshold_tops" value="" placeholder="Default (7)"`,
			},
		},
		{
			name:       "share and occasion counts",
			links:      []service.ShareLink{{ID: uuid.Must(uuid.NewV7())}, {ID: uuid.Must(uuid.NewV7()), ExpiresAt: &pastTime}},
			occasions:  []service.Occasion{{ID: uuid.Must(uuid.NewV7()), Name: "Work"}, {ID: uuid.Must(uuid.NewV7()), Name: "Old", Archived: true}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"1 active link", "1 occasion"},
		},
		{
			name:       "no share links or occasions",
			wantStatus: http.StatusOK,
			wantInBody: []string{"No share links yet", "No occasions", "Built-in rules"},
		},
		{
			name:       "colour pairs row",
			colours:    []service.ColourOverride{{A: "Black", B: "Navy", Verdict: "fine"}, {A: "Green", B: "Red", Verdict: "fine"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="colour-pairs"`, `href="#colour-pairs"`, "2 custom pairs", `hx-get="/settings/colour-pairs"`, "Mark a pair as fine or as a clash"},
		},
		{
			name:       "danger zone asks for the account email",
			settings:   service.Settings{AccountEmail: "me@example.com"},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Delete account", `hx-post="/account/delete"`, "me@example.com", "fresh, empty account"},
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

			handler, svc, shares, occasions, colourPairs := setupSettingsShowTest(t)
			svc.EXPECT().GetSettings(mock.Anything).Return(tt.settings, tt.err)
			if tt.err == nil {
				shares.EXPECT().ListShareLinks(mock.Anything).Return(tt.links, nil)
				occasions.EXPECT().List(mock.Anything).Return(tt.occasions, nil)
				colourPairs.EXPECT().List(mock.Anything).Return(tt.colours, nil)
			}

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

func TestUnitSettingsHandler_SetLaundryThresholds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		body       string
		saves      *service.LaundryThresholds
		saveErr    error
		wantStatus int
		wantInBody []string
	}{
		{
			name:       "saves default only",
			body:       `{"laundry_threshold":"12","laundry_threshold_tops":"","laundry_threshold_bottoms":" "}`,
			saves:      &service.LaundryThresholds{Default: 12, ByCategory: map[string]int{}},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="laundry-threshold"`, `&#34;wears&#34;:12`, "Laundry thresholds saved"},
		},
		{
			name:       "saves category overrides",
			body:       `{"laundry_threshold":"5","laundry_threshold_bottoms":"10","laundry_threshold_outerwear":"30","laundry_threshold_shoes":"1"}`,
			saves:      &service.LaundryThresholds{Default: 5, ByCategory: map[string]int{"Bottoms": 10, "Outerwear": 30, "Shoes": 1}},
			wantStatus: http.StatusOK,
			wantInBody: []string{`name="laundry_threshold_bottoms" value="10"`},
		},
		{
			name:       "ignores unknown categories",
			body:       `{"laundry_threshold":"5","laundry_threshold_hats":"9"}`,
			saves:      &service.LaundryThresholds{Default: 5, ByCategory: map[string]int{}},
			wantStatus: http.StatusOK,
		},
		{name: "default zero", body: `{"laundry_threshold":"0"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Wears per wash must be between 1 and 30"}},
		{name: "default too high", body: `{"laundry_threshold":"31"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"between 1 and 30"}},
		{name: "default not a number", body: `{"laundry_threshold":"five"}`, wantStatus: http.StatusBadRequest},
		{name: "default missing", body: `{}`, wantStatus: http.StatusBadRequest},
		{
			name:       "category zero means never wash",
			body:       `{"laundry_threshold":"5","laundry_threshold_accessories":"0"}`,
			wantStatus: http.StatusOK,
			saves:      &service.LaundryThresholds{Default: 5, ByCategory: map[string]int{"Accessories": 0}},
		},
		{name: "category too high", body: `{"laundry_threshold":"5","laundry_threshold_shoes":"99"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Shoes must be between 0 (never wash) and 30"}},
		{name: "category not a number", body: `{"laundry_threshold":"5","laundry_threshold_tops":"lots"}`, wantStatus: http.StatusBadRequest},
		{name: "invalid json", body: `{`, wantStatus: http.StatusBadRequest},
		{
			name:       "store error",
			body:       `{"laundry_threshold":"6"}`,
			saves:      &service.LaundryThresholds{Default: 6, ByCategory: map[string]int{}},
			saveErr:    assert.AnError,
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save laundry thresholds"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupSettingsTest(t)
			if tt.saves != nil {
				svc.EXPECT().SetLaundryThresholds(mock.Anything, *tt.saves).Return(tt.saveErr)
			}

			w := httptest.NewRecorder()
			handler.SetLaundryThresholds(w, authedRequest(t, http.MethodPut, "/settings/laundry-threshold", strings.NewReader(tt.body), uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSettingsHandler_SetBuilderPrefs(t *testing.T) {
	t.Parallel()

	hide, show := true, false
	tests := []struct {
		name       string
		body       string
		saves      *bool
		saveErr    error
		wantStatus int
	}{
		{name: "shows accessories", body: `{"hide_accessories":"false"}`, saves: &show, wantStatus: http.StatusNoContent},
		{name: "hides accessories", body: `{"hide_accessories":"true"}`, saves: &hide, wantStatus: http.StatusNoContent},
		{name: "missing field", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "not a boolean", body: `{"hide_accessories":"maybe"}`, wantStatus: http.StatusBadRequest},
		{name: "invalid json", body: `nope`, wantStatus: http.StatusBadRequest},
		{name: "store error", body: `{"hide_accessories":"true"}`, saves: &hide, saveErr: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, svc := setupSettingsTest(t)
			if tt.saves != nil {
				svc.EXPECT().SetBuilderHideAccessories(mock.Anything, userID, *tt.saves).Return(tt.saveErr)
			}

			w := httptest.NewRecorder()
			handler.SetBuilderPrefs(w, authedRequest(t, http.MethodPut, "/settings/builder", strings.NewReader(tt.body), userID))

			assert.Equal(t, tt.wantStatus, w.Code)
		})
	}
}

func TestUnitSettingsHandler_SetHomeSentence(t *testing.T) {
	t.Parallel()

	open, closed := true, false
	tests := []struct {
		name       string
		body       string
		saves      *bool
		saveErr    error
		wantStatus int
		want       []string
	}{
		{name: "closes and offers to open", body: `{"open":"false"}`, saves: &closed, wantStatus: http.StatusOK, want: []string{`id="home-sentence-open"`, `name="open"`, `value="true"`}},
		{name: "opens and offers to close", body: `{"open":"true"}`, saves: &open, wantStatus: http.StatusOK, want: []string{`id="home-sentence-open"`, `value="false"`}},
		{name: "missing field", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "not a boolean", body: `{"open":"maybe"}`, wantStatus: http.StatusBadRequest},
		{name: "invalid json", body: `nope`, wantStatus: http.StatusBadRequest},
		{name: "store error", body: `{"open":"true"}`, saves: &open, saveErr: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, svc := setupSettingsTest(t)
			if tt.saves != nil {
				svc.EXPECT().SetHomeSentenceOpen(mock.Anything, userID, *tt.saves).Return(tt.saveErr)
			}

			w := httptest.NewRecorder()
			handler.SetHomeSentence(w, authedRequest(t, http.MethodPost, "/settings/home-sentence", strings.NewReader(tt.body), userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSettingsHandler_SetMinFit(t *testing.T) {
	t.Parallel()

	well, anyFit := service.FitWell, service.FitNone
	tests := []struct {
		name       string
		body       string
		saves      *service.FitLevel
		saveErr    error
		wantStatus int
		want       []string
	}{
		{name: "fits well", body: `{"min_fit":"4"}`, saves: &well, wantStatus: http.StatusOK, want: []string{`id="min-fit-value"`, `hx-swap-oob="true"`, "Fits well", "Saved"}},
		{name: "any fit", body: `{"min_fit":"0"}`, saves: &anyFit, wantStatus: http.StatusOK, want: []string{"Any fit"}},
		{name: "doesn't fit is not a choice", body: `{"min_fit":"1"}`, wantStatus: http.StatusBadRequest},
		{name: "not a number", body: `{"min_fit":"x"}`, wantStatus: http.StatusBadRequest},
		{name: "missing", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "invalid json", body: `nope`, wantStatus: http.StatusBadRequest},
		{name: "store error", body: `{"min_fit":"4"}`, saves: &well, saveErr: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, svc := setupSettingsTest(t)
			if tt.saves != nil {
				svc.EXPECT().SetMinFit(mock.Anything, userID, *tt.saves).Return(tt.saveErr)
			}

			w := httptest.NewRecorder()
			handler.SetMinFit(w, authedRequest(t, http.MethodPut, "/settings/min-fit", strings.NewReader(tt.body), userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.want {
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
	itemID := uuid.Must(uuid.NewV7())
	export := service.Export{
		Version:    2,
		ExportedAt: exportedAt,
		User:       service.ExportUser{Email: "me@example.com", Name: "Me"},
		Items:      []service.ExportItem{{ID: itemID, Name: "Tee", Category: "Tops", Image: &service.ExportImage{Key: "items/u/tee.webp"}}},
	}

	t.Run("downloads a zip with photos and export.json", func(t *testing.T) {
		t.Parallel()

		handler, _, exporter, images := setupSettingsExportTest(t)
		exporter.EXPECT().Export(mock.Anything).Return(export, nil)
		images.EXPECT().GetImage(mock.Anything, "items/u/tee.webp").Return([]byte("tee"), "image/webp", nil)

		w := httptest.NewRecorder()
		handler.Export(w, authedRequest(t, http.MethodGet, "/settings/export", nil, userID))

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "application/zip", w.Header().Get("Content-Type"))
		assert.Equal(t, `attachment; filename="gothreads-export-2026-12-09.zip"`, w.Header().Get("Content-Disposition"))
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))

		zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
		require.NoError(t, err)
		require.Len(t, zr.File, 2)
		assert.Equal(t, "photos/items/"+itemID.String()+"/cover.webp", zr.File[0].Name)
		assert.Equal(t, "export.json", zr.File[1].Name)
		rc, err := zr.File[1].Open()
		require.NoError(t, err)
		t.Cleanup(func() { _ = rc.Close() })
		var got map[string]any
		require.NoError(t, json.NewDecoder(rc).Decode(&got))
		assert.EqualValues(t, 2, got["version"])
		assert.Equal(t, "me@example.com", got["user"].(map[string]any)["email"])
		assert.Len(t, got["items"], 1)
	})

	t.Run("export error returns 500", func(t *testing.T) {
		t.Parallel()

		handler, _, exporter, _ := setupSettingsExportTest(t)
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

func setupSettingsShowTest(t *testing.T) (*handlers.SettingsHandler, *mocks.MockSettingsService, *mocks.MockShareService, *mocks.MockOccasionService, *mocks.MockColourOverrideService) {
	t.Helper()

	svc := mocks.NewMockSettingsService(t)
	shares := mocks.NewMockShareService(t)
	occasions := mocks.NewMockOccasionService(t)
	colourPairs := mocks.NewMockColourOverrideService(t)
	handler := handlers.NewSettingsHandler(handlers.NewSettingsHandlerInput{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Settings:  svc,
		Exporter:  mocks.NewMockAccountExporter(t),
		Images:    mocks.NewMockExportImages(t),
		Shares:    shares,
		Occasions: occasions,
		Colours:   colourPairs,
	})
	return handler, svc, shares, occasions, colourPairs
}

func setupSettingsTest(t *testing.T) (*handlers.SettingsHandler, *mocks.MockSettingsService) {
	t.Helper()

	handler, svc, _, _ := setupSettingsExportTest(t)
	return handler, svc
}

func setupSettingsExportTest(t *testing.T) (*handlers.SettingsHandler, *mocks.MockSettingsService, *mocks.MockAccountExporter, *mocks.MockExportImages) {
	t.Helper()

	svc := mocks.NewMockSettingsService(t)
	exporter := mocks.NewMockAccountExporter(t)
	images := mocks.NewMockExportImages(t)
	handler := handlers.NewSettingsHandler(handlers.NewSettingsHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Settings: svc,
		Exporter: exporter,
		Images:   images,
	})
	return handler, svc, exporter, images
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
