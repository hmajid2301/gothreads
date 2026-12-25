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

func TestUnitImportHandler_StreamEvents(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	running := func(step service.ImportStep) service.Import {
		return service.Import{ID: id, Status: service.ImportRunning, Stage: step}
	}

	tests := []struct {
		name    string
		states  []service.Import
		pollErr error
		want    []string
		count   int
	}{
		{
			name:   "pushes each new stage and stops when done",
			states: []service.Import{running(service.ImportStepBackingUp), running(service.ImportStepBackingUp), running(service.ImportStepReplacing), {ID: id, Status: service.ImportDone, Stage: service.ImportStepDone}},
			want:   []string{"Backing up", "Replacing data", "Done"},
			count:  3,
		},
		{
			name:   "pushes the failure",
			states: []service.Import{{ID: id, Status: service.ImportFailed, Stage: service.ImportStepFailed, Error: "The import failed and nothing was changed."}},
			want:   []string{"Nothing was changed", "Import failed"},
			count:  1,
		},
		{name: "poll error ends silently", pollErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockImportProgressReader(t)
			if tt.pollErr != nil {
				svc.EXPECT().Get(mock.Anything, id).Return(service.Import{}, tt.pollErr).Once()
			}
			for _, s := range tt.states {
				svc.EXPECT().Get(mock.Anything, id).Return(s, nil).Once()
			}
			handler := NewImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)
			handler.poll = time.Millisecond
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			w := &flushRecorder{header: map[string][]string{}}
			req := httptest.NewRequest("GET", "/settings/import/x/events", nil).WithContext(ctx)
			req.SetPathValue("id", id.String())

			handler.StreamEvents(w, req)

			require.NoError(t, ctx.Err(), "stream should end on its own")
			for _, want := range tt.want {
				assert.Contains(t, w.body.String(), want)
			}
			assert.Equal(t, tt.count, countMessages(w.body.String()))
		})
	}
}

func countMessages(body string) int {
	n := 0
	for i := 0; i+1 < len(body); i++ {
		if body[i] == '\n' && body[i+1] == '\n' {
			n++
		}
	}
	return n
}
