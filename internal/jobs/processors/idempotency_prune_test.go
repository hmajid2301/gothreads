package processors_test

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobs/processors"
	"gothreads/internal/jobs/processors/mocks"
)

func TestUnitIdempotencyKeyPrune_Process(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")

	tests := []struct {
		name    string
		pruned  int64
		err     error
		wantLog string
	}{
		{name: "logs the pruned count", pruned: 4, wantLog: "pruned=4"},
		{name: "wraps prune errors", err: boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockIdempotencyPruneService(t)
			svc.EXPECT().Prune(mock.Anything).Return(tt.pruned, tt.err)
			var logs bytes.Buffer
			p := &processors.IdempotencyKeyPrune{Svc: svc, Logger: slog.New(slog.NewTextHandler(&logs, nil))}

			err := p.Process(t.Context(), nil)

			if tt.err != nil {
				require.ErrorIs(t, err, boom)
				require.ErrorContains(t, err, "failed to prune idempotency keys")
				return
			}
			require.NoError(t, err)
			assert.Contains(t, logs.String(), tt.wantLog)
		})
	}
}
