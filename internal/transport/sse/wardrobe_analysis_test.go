package sse

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/sse/mocks"
)

func TestUnitWardrobeAnalysisHandler_StreamEvents(t *testing.T) {
	t.Parallel()

	running := service.WardrobeAnalysisState{Status: service.WardrobeAnalysisRunning}
	done := service.WardrobeAnalysisState{Status: service.WardrobeAnalysisDone, Result: ai.WardrobeAnalysis{Summary: "Solid basics."}}

	tests := []struct {
		name    string
		states  []service.WardrobeAnalysisState
		pollErr error
		want    string
	}{
		{name: "sends the result once running settles", states: []service.WardrobeAnalysisState{running, done}, want: "Solid basics."},
		{name: "sends the failure card", states: []service.WardrobeAnalysisState{{Status: service.WardrobeAnalysisFailed}}, want: "The last analysis failed"},
		{name: "poll error ends silently", pollErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			svc := mocks.NewMockWardrobeAnalysisService(t)
			if tt.pollErr != nil {
				svc.EXPECT().LatestWardrobeAnalysis(mock.Anything, userID).Return(service.WardrobeAnalysisState{}, tt.pollErr).Once()
			}
			for _, s := range tt.states {
				svc.EXPECT().LatestWardrobeAnalysis(mock.Anything, userID).Return(s, nil).Once()
			}

			handler := NewWardrobeAnalysisHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)
			handler.poll = time.Millisecond
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			w := &flushRecorder{header: map[string][]string{}}

			handler.StreamEvents(w, httptest.NewRequest("GET", "/wardrobe/analysis/events", nil).WithContext(ctx), userID)

			require.NoError(t, ctx.Err(), "stream should end on its own")
			if tt.want == "" {
				assert.Empty(t, w.body.String())
				return
			}
			assert.Contains(t, w.body.String(), "data: ")
			assert.Contains(t, w.body.String(), tt.want)
			assert.NotContains(t, w.body.String(), "sse-connect", "final card must not reconnect")
		})
	}
}
