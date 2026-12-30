package processors_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobs/processors"
	"gothreads/internal/jobs/processors/mocks"
	"gothreads/internal/service"
)

func TestUnitOrphanPhotoSweep_Process(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	tests := []struct {
		name string
		err  error
	}{
		{name: "runs the sweep"},
		{name: "wraps sweep errors", err: boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockOrphanPhotoSweepService(t)
			svc.EXPECT().Run(mock.Anything).Return(service.OrphanSweepResult{Found: 1}, tt.err).Once()

			err := (&processors.OrphanPhotoSweep{Svc: svc}).Process(t.Context(), nil)

			if tt.err != nil {
				require.ErrorIs(t, err, boom)
				return
			}
			require.NoError(t, err)
		})
	}
}
