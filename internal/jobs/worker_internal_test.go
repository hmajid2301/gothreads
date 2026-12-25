package jobs

import (
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"

	storequeue "gothreads/internal/store/queue"
)

func TestUnitAppWorker_Timeout(t *testing.T) {
	t.Parallel()

	w := &appWorker{timeouts: map[string]time.Duration{"account.import": time.Hour}}

	tests := []struct {
		kind string
		want time.Duration
	}{
		{kind: "account.import", want: time.Hour},
		{kind: "item.analyze_upload", want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			t.Parallel()

			got := w.Timeout(&river.Job[storequeue.JobArgs]{Args: storequeue.JobArgs{JobKind: tt.kind}})

			assert.Equal(t, tt.want, got)
		})
	}
}
