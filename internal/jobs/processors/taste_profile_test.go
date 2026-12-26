package processors_test

import (
	"bytes"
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

	"gothreads/internal/jobs/processors"
	"gothreads/internal/jobs/processors/mocks"
	storequeue "gothreads/internal/store/queue"
)

func TestUnitTasteProfileRefresh_Process(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")

	tests := []struct {
		name      string
		refreshed bool
		err       error
		wantLog   string
	}{
		{name: "logs a refresh at info", refreshed: true, wantLog: `level=INFO msg="refreshed taste profile"`},
		{name: "logs a skip at debug", refreshed: false, wantLog: `level=DEBUG msg="taste profile unchanged"`},
		{name: "wraps refresh errors", err: boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockTasteProfileRefresher(t)
			svc.EXPECT().Refresh(mock.Anything, false).Return(tt.refreshed, tt.err).Once()
			var logs bytes.Buffer
			p := &processors.TasteProfileRefresh{Svc: svc, Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}

			err := p.Process(t.Context(), nil)

			if tt.err != nil {
				require.ErrorIs(t, err, boom)
				require.ErrorContains(t, err, "failed to refresh taste profile")
				return
			}
			require.NoError(t, err)
			assert.Contains(t, logs.String(), tt.wantLog)
		})
	}
}

func TestUnitNewTasteProfileFanOut(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	users := mocks.NewMockActiveUserLister(t)
	queue := mocks.NewMockUserJobEnqueuer(t)
	users.EXPECT().ListActiveUserIDs(mock.Anything).Return([]uuid.UUID{userID}, nil)
	queue.EXPECT().Enqueue(mock.Anything, storequeue.EnqueueInput{
		Kind:     processors.TasteProfileRefreshUserKind,
		UserID:   userID.String(),
		DedupKey: fmt.Sprintf("%s:%s", processors.TasteProfileRefreshUserKind, userID),
		Options:  storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1, UniquePeriod: 24 * time.Hour},
	}).Return(storequeue.EnqueueResult{}, nil).Once()
	p := processors.NewTasteProfileFanOut(processors.TasteProfileFanOutInput{
		Users: users, Queue: queue, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	err := p.Process(t.Context(), nil)

	require.NoError(t, err)
}

func TestUnitTasteRefreshNow_Process(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	payload, err := json.Marshal(map[string]string{"job_id": jobID.String()})
	require.NoError(t, err)

	tests := []struct {
		name    string
		payload json.RawMessage
		setup   func(svc *mocks.MockTasteRefreshJobService)
		wantErr string
	}{
		{
			name:    "processes the app job",
			payload: payload,
			setup: func(svc *mocks.MockTasteRefreshJobService) {
				svc.EXPECT().ProcessRefreshJob(mock.Anything, jobID).Return(nil).Once()
			},
		},
		{name: "bad payload", payload: json.RawMessage(`{`), setup: func(*mocks.MockTasteRefreshJobService) {}, wantErr: "failed to unmarshal taste refresh payload"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockTasteRefreshJobService(t)
			tt.setup(svc)

			err := (&processors.TasteRefreshNow{Svc: svc}).Process(t.Context(), tt.payload)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
