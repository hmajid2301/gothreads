package processors_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/jobs/processors/mocks"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

func TestUnitAchievementsSweep_Process(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		payload  string
		saved    string
		savedErr error
		sweepErr error
		wantZone string
		wantErr  string
	}{
		{name: "saved location zone wins", payload: `{"timezone":"Europe/Paris"}`, saved: "Asia/Tokyo", wantZone: "Asia/Tokyo"},
		{name: "falls back to the request zone", payload: `{"timezone":"Europe/Paris"}`, wantZone: "Europe/Paris"},
		{name: "nightly fan-out has no payload", payload: `null`, savedErr: errors.New("boom"), wantZone: "UTC"},
		{name: "wraps sweep error", payload: `{}`, sweepErr: errors.New("boom"), wantZone: "UTC", wantErr: "failed to sweep achievements"},
		{name: "rejects a bad payload", payload: `[`, wantErr: "failed to decode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := mocks.NewMockAchievementsSweeper(t)
			zones := mocks.NewMockTimezoneLookup(t)
			if tt.wantZone != "" {
				zones.EXPECT().LocationTimezone(mock.Anything).Return(tt.saved, tt.savedErr)
				svc.EXPECT().Sweep(mock.MatchedBy(func(ctx context.Context) bool {
					return clock.Location(ctx).String() == tt.wantZone
				})).Return(2, tt.sweepErr)
			}
			p := &processors.AchievementsSweep{Svc: svc, Zones: zones, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

			err := p.Process(t.Context(), json.RawMessage(tt.payload))

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitAchievementsSweepEnqueuer(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	now := time.Date(2026, 12, 26, 10, 15, 42, 0, time.UTC)

	tests := []struct {
		name    string
		err     error
		wantErr string
	}{
		{name: "coalesces onto the next minute boundary"},
		{name: "wraps enqueue error", err: errors.New("boom"), wantErr: "failed to enqueue achievements sweep"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			queue := mocks.NewMockUserJobEnqueuer(t)
			queue.EXPECT().Enqueue(mock.Anything, mock.MatchedBy(func(in storequeue.EnqueueInput) bool {
				payload, err := json.Marshal(in.Payload)
				return err == nil && in.Kind == processors.AchievementsSweepKind && in.UserID == userID.String() &&
					in.DedupKey == fmt.Sprintf("achievements_sweep:debounce:%s", userID) && string(payload) == `{"timezone":"Europe/London"}` &&
					in.Options.UniquePeriod == time.Minute && in.Options.ScheduledAt.Equal(time.Date(2026, 12, 26, 10, 16, 0, 0, time.UTC))
			})).Return(storequeue.EnqueueResult{}, tt.err)
			e := &processors.AchievementsSweepEnqueuer{Queue: queue, Now: func() time.Time { return now }}

			err := e.EnqueueAchievementsSweep(t.Context(), service.EnqueueAchievementsSweepInput{UserID: userID, Timezone: "Europe/London"})

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			assert.NoError(t, err)
		})
	}
}
