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
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWardrobeAnalysisHandler_Show(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		state    service.WardrobeAnalysisState
		err      error
		wantCode int
		want     []string
	}{
		{name: "never run offers the button", wantCode: http.StatusOK, want: []string{"Analyse my wardrobe", `hx-post="/wardrobe/analysis"`}},
		{name: "running listens for the result", state: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisRunning}, wantCode: http.StatusOK, want: []string{`sse-connect="/wardrobe/analysis/events"`, "Analysing your wardrobe", "usually takes under a minute"}},
		{
			name: "done shows all four sections",
			state: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisDone, Result: ai.WardrobeAnalysis{
				Summary: "Solid basics.", MissingItems: []string{"Rain jacket"}, Strengths: []string{"Denim"}, Tips: []string{"Layer more"},
			}},
			wantCode: http.StatusOK,
			want:     []string{"Solid basics.", "Missing items", "Rain jacket", "Strengths", "Denim", "Tips", "Layer more", "Re-analyse"},
		},
		{name: "failed offers retry", state: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisFailed}, wantCode: http.StatusOK, want: []string{"Try again", "The last analysis failed."}},
		{name: "failed shows the reason", state: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisFailed, Message: "AI is busy"}, wantCode: http.StatusOK, want: []string{"AI is busy", "Try again"}},
		{name: "service error", err: assert.AnError, wantCode: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, svc := setupWardrobeAnalysisTest(t)
			svc.EXPECT().LatestWardrobeAnalysis(mock.Anything, userID).Return(tt.state, tt.err)

			req := authedRequest(t, http.MethodGet, "/wardrobe/analysis", nil, userID)
			req.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()
			handler.Show(w, req)

			assert.Equal(t, tt.wantCode, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitWardrobeAnalysisHandler_ShowFullPage(t *testing.T) {
	t.Parallel()

	handler, _ := setupWardrobeAnalysisTest(t)

	w := httptest.NewRecorder()
	handler.Show(w, authedRequest(t, http.MethodGet, "/wardrobe/analysis", nil, uuid.Must(uuid.NewV7())))

	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Equal(t, "/wardrobe", w.Header().Get("Location"))
}

func TestUnitWardrobeAnalysisHandler_Analyse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		wantCode int
		want     string
	}{
		{name: "returns the running card", wantCode: http.StatusOK, want: "Analysing your wardrobe"},
		{name: "empty wardrobe", err: service.ErrEmptyWardrobe, wantCode: http.StatusBadRequest, want: "Add some items"},
		{name: "enqueue failure", err: assert.AnError, wantCode: http.StatusInternalServerError, want: "Failed to start wardrobe analysis"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, svc := setupWardrobeAnalysisTest(t)
			svc.EXPECT().EnqueueWardrobeAnalysis(mock.Anything, userID).Return(tt.err)

			w := httptest.NewRecorder()
			handler.Analyse(w, authedRequest(t, http.MethodPost, "/wardrobe/analysis", nil, userID))

			assert.Equal(t, tt.wantCode, w.Code)
			assert.Contains(t, w.Body.String()+w.Header().Get("HX-Trigger"), tt.want)
		})
	}
}

func setupWardrobeAnalysisTest(t *testing.T) (*handlers.WardrobeAnalysisHandler, *mocks.MockWardrobeAnalysisService) {
	t.Helper()
	svc := mocks.NewMockWardrobeAnalysisService(t)
	return handlers.NewWardrobeAnalysisHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc), svc
}
