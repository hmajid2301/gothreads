package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

func TestJobHandler_Work(t *testing.T) {
	t.Parallel()

	t.Run("dispatches to registered processor by kind", func(t *testing.T) {
		t.Parallel()

		processor := &fakeProcessor{}
		userID := uuid.Must(uuid.NewV7())
		payload := jobpayloads.AnalyzeUploadJob{JobID: uuid.Must(uuid.NewV7()), SourceImageKey: "items/source.png"}
		payloadBytes, err := json.Marshal(payload)
		require.NoError(t, err)

		h := NewJobHandler()
		h.Register(service.ItemAnalyzeUploadJobKind, processor)
		err = h.Work(t.Context(), storequeue.JobArgs{
			JobKind: service.ItemAnalyzeUploadJobKind,
			Payload: payloadBytes,
			UserID:  userID.String(),
		})
		require.NoError(t, err)
		require.Len(t, processor.calls, 1)
		assert.Equal(t, userID, identity.MustGetFromContext(processor.calls[0].ctx).UserID)
	})

	t.Run("runs system processor without user", func(t *testing.T) {
		t.Parallel()

		processor := &fakeProcessor{}
		h := NewJobHandler()
		h.RegisterSystem("nightly", processor)

		err := h.Work(t.Context(), storequeue.JobArgs{JobKind: "nightly"})

		require.NoError(t, err)
		require.Len(t, processor.calls, 1)
		assert.False(t, identity.GetFromContext(processor.calls[0].ctx).IsAuthenticated)
	})

	t.Run("returns error for unregistered kind", func(t *testing.T) {
		t.Parallel()

		h := NewJobHandler()
		err := h.Work(t.Context(), storequeue.JobArgs{JobKind: "unknown"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to find processor for job kind")
	})

	t.Run("wraps processor error", func(t *testing.T) {
		t.Parallel()

		processor := &fakeProcessor{err: errors.New("boom")}
		userID := uuid.Must(uuid.NewV7())
		payload := jobpayloads.AnalyzeUploadJob{JobID: uuid.Must(uuid.NewV7()), SourceImageKey: "items/source.png"}
		payloadBytes, err := json.Marshal(payload)
		require.NoError(t, err)

		h := NewJobHandler()
		h.Register(service.ItemAnalyzeUploadJobKind, processor)
		err = h.Work(t.Context(), storequeue.JobArgs{
			JobKind: service.ItemAnalyzeUploadJobKind,
			Payload: payloadBytes,
			UserID:  userID.String(),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "process job kind")
	})

	t.Run("returns error for missing user ID", func(t *testing.T) {
		t.Parallel()

		processor := &fakeProcessor{}
		payloadBytes, err := json.Marshal(jobpayloads.AnalyzeUploadJob{JobID: uuid.Must(uuid.NewV7()), SourceImageKey: "items/source.png"})
		require.NoError(t, err)

		h := NewJobHandler()
		h.Register(service.ItemAnalyzeUploadJobKind, processor)
		err = h.Work(t.Context(), storequeue.JobArgs{
			JobKind: service.ItemAnalyzeUploadJobKind,
			Payload: payloadBytes,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to set job auth context")
		assert.Contains(t, err.Error(), "failed to get job user ID")
		require.Empty(t, processor.calls)
	})

	t.Run("returns error for invalid user ID", func(t *testing.T) {
		t.Parallel()

		processor := &fakeProcessor{}
		payload := jobpayloads.AnalyzeUploadJob{JobID: uuid.Must(uuid.NewV7()), SourceImageKey: "items/source.png"}
		payloadBytes, err := json.Marshal(payload)
		require.NoError(t, err)

		h := NewJobHandler()
		h.Register(service.ItemAnalyzeUploadJobKind, processor)
		err = h.Work(t.Context(), storequeue.JobArgs{
			JobKind: service.ItemAnalyzeUploadJobKind,
			Payload: payloadBytes,
			UserID:  "not-a-uuid",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "set job auth context")
		require.Empty(t, processor.calls)
	})

	t.Run("panics on duplicate kind registration", func(t *testing.T) {
		t.Parallel()

		h := NewJobHandler()
		h.Register(service.ItemAnalyzeUploadJobKind, &fakeProcessor{})
		assert.Panics(t, func() {
			h.Register(service.ItemAnalyzeUploadJobKind, &fakeProcessor{})
		})
	})
}

type processorCall struct {
	ctx     context.Context
	payload json.RawMessage
}

type fakeProcessor struct {
	calls []processorCall
	err   error
}

func (f *fakeProcessor) Process(ctx context.Context, payload json.RawMessage) error {
	f.calls = append(f.calls, processorCall{ctx: ctx, payload: payload})
	return f.err
}
