package processors_test

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobs/processors"
	"gothreads/internal/jobs/processors/mocks"
	storequeue "gothreads/internal/store/queue"
)

func TestUnitUserFanOut_Process(t *testing.T) {
	t.Parallel()

	first := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	errBoom := errors.New("boom")

	tests := []struct {
		name    string
		options storequeue.EnqueueOptions
		setup   func(users *mocks.MockActiveUserLister, queue *mocks.MockUserJobEnqueuer)
		wantErr string
	}{
		{
			name: "enqueues one job per active user",
			setup: func(users *mocks.MockActiveUserLister, queue *mocks.MockUserJobEnqueuer) {
				users.EXPECT().ListActiveUserIDs(mock.Anything).Return([]uuid.UUID{first, second}, nil)
				for _, id := range []uuid.UUID{first, second} {
					queue.EXPECT().Enqueue(mock.Anything, fanOutInput(id)).Return(storequeue.EnqueueResult{}, nil)
				}
			},
		},
		{
			name:    "passes queue and max attempts through with a daily dedup window",
			options: storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1},
			setup: func(users *mocks.MockActiveUserLister, queue *mocks.MockUserJobEnqueuer) {
				users.EXPECT().ListActiveUserIDs(mock.Anything).Return([]uuid.UUID{first}, nil)
				in := fanOutInput(first)
				in.Options = storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1, UniquePeriod: 24 * time.Hour}
				queue.EXPECT().Enqueue(mock.Anything, in).Return(storequeue.EnqueueResult{}, nil)
			},
		},
		{
			name: "wraps list error",
			setup: func(users *mocks.MockActiveUserLister, _ *mocks.MockUserJobEnqueuer) {
				users.EXPECT().ListActiveUserIDs(mock.Anything).Return(nil, errBoom)
			},
			wantErr: "failed to list active users",
		},
		{
			name: "wraps enqueue error",
			setup: func(users *mocks.MockActiveUserLister, queue *mocks.MockUserJobEnqueuer) {
				users.EXPECT().ListActiveUserIDs(mock.Anything).Return([]uuid.UUID{first}, nil)
				queue.EXPECT().Enqueue(mock.Anything, fanOutInput(first)).Return(storequeue.EnqueueResult{}, errBoom)
			},
			wantErr: "failed to enqueue",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			users := mocks.NewMockActiveUserLister(t)
			queue := mocks.NewMockUserJobEnqueuer(t)
			tt.setup(users, queue)
			p := &processors.UserFanOut{
				Kind:    processors.TasteProfileRefreshKind,
				Users:   users,
				Queue:   queue,
				Options: tt.options,
				Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
			}

			err := p.Process(t.Context(), nil)

			if tt.wantErr != "" {
				require.ErrorIs(t, err, errBoom)
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func fanOutInput(userID uuid.UUID) storequeue.EnqueueInput {
	return storequeue.EnqueueInput{
		Kind:     processors.TasteProfileRefreshKind,
		UserID:   userID.String(),
		DedupKey: fmt.Sprintf("%s:%s", processors.TasteProfileRefreshKind, userID),
		Options:  storequeue.EnqueueOptions{UniquePeriod: 24 * time.Hour},
	}
}
