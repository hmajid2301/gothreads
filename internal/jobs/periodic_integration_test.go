//go:build integration

package jobs_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/jobs"
)

func TestIntegrationPeriodicJobs_EnqueuesOncePerPeriod(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	processor := &countingProcessor{}
	workerClient, err := jobs.NewWorkerClient(pool, jobs.NewJobHandler(), jobs.WorkerConfig{
		Periodic: []jobs.Periodic{{
			Name:      "test_periodic",
			Schedule:  jobs.Schedule{Timing: river.PeriodicInterval(200 * time.Millisecond), Period: time.Hour},
			Processor: processor,
		}},
	})
	require.NoError(t, err)

	require.NoError(t, workerClient.Start(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		_ = workerClient.Stop(ctx)
	})

	require.Eventually(t, func() bool { return processor.calls.Load() >= 1 }, 15*time.Second, 50*time.Millisecond)
	time.Sleep(time.Second)

	var count int
	err = pool.QueryRow(t.Context(), "SELECT count(*) FROM river_job WHERE args->>'kind' = 'test_periodic'").Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.EqualValues(t, 1, processor.calls.Load())
}

type countingProcessor struct {
	calls atomic.Int32
}

func (p *countingProcessor) Process(context.Context, json.RawMessage) error {
	p.calls.Add(1)
	return nil
}
