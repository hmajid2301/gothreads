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
	"gothreads/internal/transport/sse/mocks"
)

func TestUnitFormalityBackfillHandler_StreamEvents(t *testing.T) {
	t.Parallel()

	running := service.FormalityBackfillState{Status: service.FormalityBackfillRunning}
	done := service.FormalityBackfillState{Status: service.FormalityBackfillDone}
	suit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Check Suit", Category: "Outerwear"}

	tests := []struct {
		name    string
		states  []service.FormalityBackfillState
		review  *service.FormalityReview
		pollErr error
		want    string
	}{
		{
			name:   "sends the review once running settles",
			states: []service.FormalityBackfillState{running, done},
			review: &service.FormalityReview{State: done, Rows: []service.FormalityReviewRow{{Item: suit, Suggested: "smart"}}},
			want:   "Review 1 suggestion",
		},
		{
			name:   "sends the failure card",
			states: []service.FormalityBackfillState{{Status: service.FormalityBackfillFailed}},
			review: &service.FormalityReview{State: service.FormalityBackfillState{Status: service.FormalityBackfillFailed, Message: "AI is down"}, Missing: 3},
			want:   "AI is down",
		},
		{name: "poll error ends silently", pollErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			svc := mocks.NewMockFormalityBackfillService(t)
			if tt.pollErr != nil {
				svc.EXPECT().Latest(mock.Anything, userID).Return(service.FormalityBackfillState{}, tt.pollErr).Once()
			}
			for _, s := range tt.states {
				svc.EXPECT().Latest(mock.Anything, userID).Return(s, nil).Once()
			}
			if tt.review != nil {
				svc.EXPECT().Review(mock.Anything, userID).Return(*tt.review, nil).Once()
			}

			handler := NewFormalityBackfillHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)
			handler.poll = time.Millisecond
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			w := &flushRecorder{header: map[string][]string{}}

			handler.StreamEvents(w, httptest.NewRequest("GET", "/items/formality/events", nil).WithContext(ctx), userID)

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
