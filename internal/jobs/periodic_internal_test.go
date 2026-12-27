package jobs

import (
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitDaily_Next(t *testing.T) {
	t.Parallel()

	plusOne := time.FixedZone("UTC+1", 3600)
	tests := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{name: "before run time", now: time.Date(2026, 12, 26, 2, 59, 0, 0, time.UTC), want: time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC)},
		{name: "at run time", now: time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC), want: time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)},
		{name: "after run time", now: time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC), want: time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)},
		{name: "month rollover", now: time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC), want: time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)},
		{name: "non-UTC input", now: time.Date(2026, 12, 26, 3, 30, 0, 0, plusOne), want: time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Daily(3, 0).Timing.Next(tt.now)

			assert.Equal(t, tt.want, got)
			assert.Equal(t, time.UTC, got.Location())
		})
	}
}

func TestUnitPeriodicJobs(t *testing.T) {
	t.Parallel()

	processor := &fakeProcessor{}
	tests := []struct {
		name         string
		entries      []Periodic
		wantErr      string
		attempts     int
		wantPriority int
	}{
		{name: "valid entry", entries: []Periodic{{Name: "nightly", Schedule: Daily(3, 0), Processor: processor}}},
		{name: "bounded attempts", entries: []Periodic{{Name: "nightly", Schedule: Daily(3, 0), Processor: processor, MaxAttempts: 5}}, attempts: 5},
		{name: "low priority entry", entries: []Periodic{{Name: "nightly", Schedule: Daily(3, 0), Processor: processor, Priority: 4}}, wantPriority: 4},
		{name: "empty name", entries: []Periodic{{Schedule: Daily(3, 0), Processor: processor}}, wantErr: "name is required"},
		{
			name: "duplicate name",
			entries: []Periodic{
				{Name: "nightly", Schedule: Daily(3, 0), Processor: processor},
				{Name: "nightly", Schedule: Daily(4, 0), Processor: processor},
			},
			wantErr: "duplicate name",
		},
		{name: "nil schedule", entries: []Periodic{{Name: "nightly", Processor: processor}}, wantErr: "schedule is required"},
		{name: "nil processor", entries: []Periodic{{Name: "nightly", Schedule: Daily(3, 0)}}, wantErr: "processor is required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			specs, err := periodicJobs(tt.entries)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Len(t, specs, 1)
			assert.Equal(t, "nightly", specs[0].ID)
			assert.Equal(t, "nightly", specs[0].Args.JobKind)
			assert.Equal(t, "nightly", specs[0].Args.DedupKey)
			assert.Empty(t, specs[0].Args.UserID)
			assert.Equal(t, river.UniqueOpts{ByArgs: true, ByPeriod: 24 * time.Hour}, specs[0].Opts.UniqueOpts)
			assert.Equal(t, tt.attempts, specs[0].Opts.MaxAttempts)
			assert.Equal(t, tt.wantPriority, specs[0].Opts.Priority)
		})
	}
}
