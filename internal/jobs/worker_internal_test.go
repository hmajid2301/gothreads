package jobs

import (
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"

	storequeue "gothreads/internal/store/queue"
)

func TestUnitAppWorker_NextRetry(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	w := &appWorker{
		retries: map[string][]time.Duration{"weather": {time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}},
		now:     func() time.Time { return now },
	}

	tests := []struct {
		name    string
		kind    string
		attempt int
		want    time.Duration
	}{
		{name: "first failure", kind: "weather", attempt: 1, want: time.Minute},
		{name: "third failure", kind: "weather", attempt: 3, want: 30 * time.Minute},
		{name: "last delay repeats", kind: "weather", attempt: 7, want: 2 * time.Hour},
		{name: "other kinds keep river's policy", kind: "item.analyze_upload", attempt: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := w.NextRetry(&river.Job[storequeue.JobArgs]{JobRow: &rivertype.JobRow{Attempt: tt.attempt}, Args: storequeue.JobArgs{JobKind: tt.kind}})

			if tt.want == 0 {
				assert.True(t, got.IsZero())
				return
			}
			assert.False(t, got.Before(now.Add(tt.want)))
			assert.False(t, got.After(now.Add(tt.want+tt.want/10)))
		})
	}
}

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

func TestUnitRiverConfig_KeepsDefaultRetention(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  WorkerConfig
	}{
		{name: "no extra queues", cfg: WorkerConfig{}},
		{name: "weather history queue", cfg: WorkerConfig{ExtraQueues: map[string]int{"weather_history": 1}, Retries: map[string][]time.Duration{"weather_history_fetch": {time.Minute}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := riverConfig(tt.cfg, river.NewWorkers(), nil).WithDefaults()

			assert.Equal(t, 24*time.Hour, got.CompletedJobRetentionPeriod)
			assert.Equal(t, 24*time.Hour, got.CancelledJobRetentionPeriod)
			assert.Equal(t, 7*24*time.Hour, got.DiscardedJobRetentionPeriod)
			for name, maxWorkers := range tt.cfg.ExtraQueues {
				assert.Equal(t, maxWorkers, got.Queues[name].MaxWorkers)
			}
		})
	}
}
