package store_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/store"
	"gothreads/internal/telemetry"
)

func TestIntegrationRiverStats_Backlog(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	stats := store.NewRiverStats(pool)

	got, err := stats.Backlog(t.Context())
	require.NoError(t, err)
	assert.Empty(t, got, "empty queue")

	insert := func(queue, state string, scheduledAgo time.Duration) {
		t.Helper()
		finalized := "NULL"
		if state == "completed" {
			finalized = "now()"
		}
		_, err := pool.Exec(t.Context(),
			`INSERT INTO river_job (queue, state, kind, args, max_attempts, scheduled_at, finalized_at)
			 VALUES ($1, $2::river_job_state, 'app_job', '{}', 3, now() - $3::interval, `+finalized+`)`,
			queue, state, scheduledAgo.String())
		require.NoError(t, err)
	}
	insert("ai", "available", 10*time.Minute)
	insert("ai", "available", time.Minute)
	insert("ai", "running", 0)
	insert("default", "retryable", -5*time.Minute)
	insert("default", "completed", time.Hour)

	got, err = stats.Backlog(t.Context())
	require.NoError(t, err)
	require.Len(t, got, 3, "completed jobs are not backlog")
	assert.Equal(t, "ai", got[0].Queue)
	assert.Equal(t, "available", got[0].State)
	assert.Equal(t, int64(2), got[0].Jobs)
	assert.InDelta(t, 600, got[0].OldestSeconds, 30, "oldest available job age")
	assert.Equal(t, telemetry.QueueBacklog{Queue: "ai", State: "running", Jobs: 1}, withoutAge(got[1]))
	assert.Equal(t, telemetry.QueueBacklog{Queue: "default", State: "retryable", Jobs: 1}, got[2], "a retry scheduled in the future is not negative age")
}

func withoutAge(b telemetry.QueueBacklog) telemetry.QueueBacklog {
	b.OldestSeconds = 0
	return b
}
