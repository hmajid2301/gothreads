package queue

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
)

type storedJob struct {
	ID          int64
	Kind        string
	State       string
	Queue       string
	Priority    int16
	MaxAttempts int16
	Args        []byte
}

type storedEnvelope struct {
	Version       int            `json:"version"`
	Kind          string         `json:"kind"`
	Payload       map[string]any `json:"payload"`
	Metadata      map[string]any `json:"metadata"`
	UserID        string         `json:"user_id"`
	CorrelationID string         `json:"correlation_id"`
	DedupKey      string         `json:"dedup_key"`
}

func TestIntegrationStore_MigrationStateSeeded(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))

	var versions []int64
	rows, err := pool.Query(t.Context(), `SELECT version FROM river_migration WHERE line = 'main' ORDER BY version`)
	require.NoError(t, err)
	defer rows.Close()

	for rows.Next() {
		var version int64
		require.NoError(t, rows.Scan(&version))
		versions = append(versions, version)
	}
	require.NoError(t, rows.Err())
	require.Equal(t, []int64{1, 2, 3, 4, 5, 6, 7, 8}, versions)
}

func TestIntegrationStore_MigrationMatchesRiverMigrator(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), &rivermigrate.Config{Schema: "public"})
	require.NoError(t, err)

	result, err := migrator.Migrate(t.Context(), rivermigrate.DirectionUp, nil)
	require.NoError(t, err)
	require.Empty(t, result.Versions)
}

func TestIntegrationStore_Enqueue(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store := newTestStore(t, pool)
	ctx := newAuthenticatedContext(t)

	tests := []struct {
		name     string
		input    EnqueueInput
		wantKind string
		wantMeta map[string]any
	}{
		{
			name: "stores generic envelope with options",
			input: EnqueueInput{
				Kind:    "item.analyze_image",
				Payload: map[string]any{"item_id": "item-123", "image_url": "https://example.com/image.jpg"},
				Metadata: map[string]any{
					"source": "upload",
				},
				UserID:        "user-123",
				CorrelationID: "corr-123",
				Options: EnqueueOptions{
					Queue:       "ai",
					Priority:    2,
					MaxAttempts: 5,
				},
			},
			wantKind: "item.analyze_image",
			wantMeta: map[string]any{"source": "upload"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := store.Enqueue(ctx, tt.input)
			require.NoError(t, err)
			require.Positive(t, result.JobID)
			require.False(t, result.UniqueSkippedAsDuplicate)

			job := fetchStoredJob(t, ctx, pool, result.JobID)
			require.Equal(t, JobKind, job.Kind)
			require.Equal(t, "available", job.State)
			require.Equal(t, "ai", job.Queue)
			require.Equal(t, int16(2), job.Priority)
			require.Equal(t, int16(5), job.MaxAttempts)

			envelope := decodeEnvelope(t, job.Args)
			require.Equal(t, EnvelopeVersion, envelope.Version)
			require.Equal(t, tt.wantKind, envelope.Kind)
			require.Equal(t, tt.wantMeta, envelope.Metadata)
			require.Equal(t, tt.input.UserID, envelope.UserID)
			require.Equal(t, tt.input.CorrelationID, envelope.CorrelationID)
			require.Equal(t, tt.input.Payload.(map[string]any)["item_id"], envelope.Payload["item_id"])
		})
	}
}

func TestIntegrationStore_EnqueueTx(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store := newTestStore(t, pool)
	ctx := newAuthenticatedContext(t)

	tests := []struct {
		name        string
		commit      bool
		wantJobRows int
	}{
		{name: "commit persists job", commit: true, wantJobRows: 1},
		{name: "rollback removes job", commit: false, wantJobRows: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
			require.NoError(t, err)

			result, err := store.EnqueueTx(ctx, tx, EnqueueInput{
				Kind:    "outfit.rate",
				Payload: map[string]any{"outfit_id": "outfit-123"},
			})
			require.NoError(t, err)
			require.Positive(t, result.JobID)

			if tt.commit {
				require.NoError(t, tx.Commit(ctx))
			} else {
				require.NoError(t, tx.Rollback(ctx))
			}

			require.Equal(t, tt.wantJobRows, countJobsByID(t, ctx, pool, result.JobID))
		})
	}
}

func TestIntegrationStore_Cancel(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store := newTestStore(t, pool)
	ctx := newAuthenticatedContext(t)

	result, err := store.Enqueue(ctx, EnqueueInput{
		Kind:    "item.analyze_image",
		Payload: map[string]any{"item_id": "item-1"},
	})
	require.NoError(t, err)
	require.Positive(t, result.JobID)
	require.False(t, result.UniqueSkippedAsDuplicate)

	cancelled, err := store.Cancel(ctx, result.JobID)
	require.NoError(t, err)
	require.Equal(t, result.JobID, cancelled.JobID)
	require.Equal(t, rivertype.JobStateCancelled, cancelled.State)

	job := fetchStoredJob(t, ctx, pool, result.JobID)
	require.Equal(t, "cancelled", job.State)
}

func TestIntegrationStore_EnqueueDeduplicates(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store := newTestStore(t, pool)
	ctx := newAuthenticatedContext(t)

	first, err := store.Enqueue(ctx, EnqueueInput{
		Kind:     "item.analyze_image",
		Payload:  map[string]any{"item_id": "item-1"},
		DedupKey: "item-1",
		Options: EnqueueOptions{
			Queue:         "ai",
			UniqueByQueue: true,
		},
	})
	require.NoError(t, err)
	require.Positive(t, first.JobID)
	require.False(t, first.UniqueSkippedAsDuplicate)

	second, err := store.Enqueue(ctx, EnqueueInput{
		Kind:     "item.analyze_image",
		Payload:  map[string]any{"item_id": "item-1"},
		DedupKey: "item-1",
		Options: EnqueueOptions{
			Queue:         "ai",
			UniqueByQueue: true,
		},
	})
	require.NoError(t, err)
	require.Equal(t, first.JobID, second.JobID)
	require.True(t, second.UniqueSkippedAsDuplicate)
	require.Equal(t, 1, countJobsByID(t, ctx, pool, first.JobID))

	job := fetchStoredJob(t, ctx, pool, first.JobID)
	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, "item-1", envelope.DedupKey)
}

func TestIntegrationStore_EnqueueUniqueAcrossFinishedStates(t *testing.T) {
	t.Parallel()

	finished := []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStateCompleted, rivertype.JobStateDiscarded, rivertype.JobStatePending,
		rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}
	tests := []struct {
		name     string
		state    string
		states   []rivertype.JobState
		wantSkip bool
	}{
		{name: "completed blocks a repeat when configured", state: "completed", states: finished, wantSkip: true},
		{name: "discarded blocks a repeat when configured", state: "discarded", states: finished, wantSkip: true},
		{name: "cancelled allows a repeat", state: "cancelled", states: finished},
		{name: "river default lets a discarded job repeat", state: "discarded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool := gothreadstest.NewDB(t)
			store := newTestStore(t, pool)
			ctx := newAuthenticatedContext(t)
			input := EnqueueInput{
				Kind: "weather_history_fetch", DedupKey: "weather:archive:bucket",
				Options: EnqueueOptions{Queue: "weather_history", UniquePeriod: 7 * 24 * time.Hour, UniqueStates: tt.states},
			}

			first, err := store.Enqueue(ctx, input)
			require.NoError(t, err)
			_, err = gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `UPDATE river_job SET state = $2, finalized_at = now() WHERE id = $1`, first.JobID, tt.state)
			require.NoError(t, err)
			second, err := store.Enqueue(ctx, input)
			require.NoError(t, err)

			require.Equal(t, tt.wantSkip, second.UniqueSkippedAsDuplicate)
		})
	}
}

func newTestStore(t *testing.T, pool *pgxpool.Pool) *Store {
	t.Helper()

	store, err := New(pool)
	require.NoError(t, err)

	return store
}

func newAuthenticatedContext(t *testing.T) context.Context {
	t.Helper()

	userID, err := uuid.NewV7()
	require.NoError(t, err)

	return identity.SetInContext(t.Context(), identity.User{
		UserID:          userID,
		IsAuthenticated: true,
	})
}

func fetchStoredJob(t *testing.T, ctx context.Context, pool *pgxpool.Pool, jobID int64) storedJob {
	t.Helper()

	var job storedJob
	err := pool.QueryRow(ctx, `
		SELECT id, kind, state::text, queue, priority, max_attempts, args
		FROM river_job
		WHERE id = $1
	`, jobID).Scan(&job.ID, &job.Kind, &job.State, &job.Queue, &job.Priority, &job.MaxAttempts, &job.Args)
	require.NoError(t, err)

	return job
}

func countJobsByID(t *testing.T, ctx context.Context, pool *pgxpool.Pool, jobID int64) int {
	t.Helper()

	var count int
	err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE id = $1`, jobID).Scan(&count)
	require.NoError(t, err)

	return count
}

func decodeEnvelope(t *testing.T, args []byte) storedEnvelope {
	t.Helper()

	var envelope storedEnvelope
	require.NoError(t, json.Unmarshal(args, &envelope))

	return envelope
}
