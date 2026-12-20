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
	return handlers.NewWardrobeAnalysisHandler(handlers.NewWardrobeAnalysisHandlerInput{
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service: svc,
	}), svc
}
