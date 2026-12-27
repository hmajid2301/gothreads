package jobs_test

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobs"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/views/components"
)

func TestIntegrationUploadReconciler_RepairsDurableOutcomes(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	reconciler := newUploadReconciler(t, pool)
	jobs := store.NewItemUploadStore(db.New(pool))
	items := service.NewItemService(service.NewItemServiceInput{Uploads: jobs})

	for _, tc := range []struct {
		name, appStatus, riverState, payload, wantStatus, wantReason string
	}{
		{"exhaustion", "processing", "discarded", `{}`, "failed", ""},
		{"blocked cancellation", "processing", "cancelled", `{"fail_reason":"blocked"}`, "needs_help", ""},
		{"recoverable", "failed", "retryable", `{}`, "retrying", ""},
		{"missing", "processing", "discarded", `{}`, "processing", "river_missing"},
		{"contradiction", "failed", "completed", `{}`, "failed", "river_completed_without_result"},
		{"committed", "completed", "discarded", `{}`, "completed", ""},
		{"cancelled", "cancelled", "cancelled", `{"fail_reason":"blocked"}`, "cancelled", ""},
		{"superseded", "failed", "retryable", `{"retried_as":"replacement"}`, "failed", ""},
		{"not dispatched", "failed", "", `{}`, "failed", ""},
		{"confirmed failure remains failed after River retention", "failed", "discarded", `{}`, "failed", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := reconcileUser(t, pool)
			job := seedReconcileUpload(t, ctx, pool, reconcileFixture{tc.appStatus, tc.riverState, tc.payload})
			if tc.name == "missing" {
				_, err := pool.Exec(ctx, `DELETE FROM river_job WHERE id = $1`, job.RiverJobID)
				require.NoError(t, err)
			}

			require.NoError(t, reconciler.RunOnce(t.Context()))
			if tc.name == "confirmed failure remains failed after River retention" {
				_, err := pool.Exec(ctx, `DELETE FROM river_job WHERE id = $1`, job.RiverJobID)
				require.NoError(t, err)
				require.NoError(t, reconciler.RunOnce(t.Context()))
			}

			row, err := db.New(pool).GetJob(ctx, db.GetJobParams{ID: job.ID, UserID: job.UserID})
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, string(row.Status))
			require.Equal(t, tc.wantReason != "", row.NeedsOperatorAt.Valid)
			if tc.wantReason == "" {
				require.Nil(t, row.OperatorReason)
				return
			}
			require.NotNil(t, row.OperatorReason)
			require.Equal(t, tc.wantReason, *row.OperatorReason)
			upload, err := items.GetItemUpload(ctx, job.UserID, job.ID)
			require.NoError(t, err)
			require.True(t, upload.Delayed(time.Now()))
			uploads, err := items.ListRecentItemUploads(ctx, job.UserID, 10)
			require.NoError(t, err)
			require.Equal(t, []service.ItemUpload{upload}, uploads)
			var panel bytes.Buffer
			require.NoError(t, components.ItemUploadQueuePanel(uploads).Render(ctx, &panel))
			require.Contains(t, panel.String(), "Delayed")
			require.NotContains(t, panel.String(), "/retry")
			claimed, err := jobs.ClaimImportRetry(ctx, job.ID, uuid.Must(uuid.NewV7()))
			require.NoError(t, err)
			require.False(t, claimed)

			require.NoError(t, reconciler.RunOnce(t.Context()))

			again, err := db.New(pool).GetJob(ctx, db.GetJobParams{ID: job.ID, UserID: job.UserID})
			require.NoError(t, err)
			require.Equal(t, row.NeedsOperatorAt, again.NeedsOperatorAt)
			require.Equal(t, row.UpdatedAt, again.UpdatedAt)
		})
	}
}

func TestIntegrationUploadReconciler_RechecksRacesUnderRLS(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	repairs := store.NewUploadReconcileStore(pool)

	retryable := reconcileFixture{"failed", "retryable", `{}`}
	for _, tc := range []struct {
		name    string
		fixture reconcileFixture
		changed string
		want    string
	}{
		{"completion won", retryable, `UPDATE jobs SET status = 'completed', result = '{"created_item_id":"saved"}' WHERE id = $1`, "completed"},
		{"cancellation won", retryable, `UPDATE jobs SET status = 'cancelled' WHERE id = $1`, "cancelled"},
		{"manual retry won", retryable, `UPDATE jobs SET payload = '{"retried_as":"replacement"}' WHERE id = $1`, "failed"},
		{"River link changed", retryable, `UPDATE jobs SET river_job_id = NULL WHERE id = $1`, "failed"},
		{"persisted result", retryable, `UPDATE jobs SET result = '{"created_item_id":"saved"}' WHERE id = $1`, "failed"},
		{"worker recorded needs help", reconcileFixture{"processing", "discarded", `{}`}, `UPDATE jobs SET status = 'needs_help' WHERE id = $1`, "needs_help"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := reconcileUser(t, pool)
			job := seedReconcileUpload(t, ctx, pool, tc.fixture)
			candidates, err := repairs.ListUnresolvedUploads(t.Context(), 100)
			require.NoError(t, err)
			var candidate service.UploadReconcileCandidate
			for _, c := range candidates {
				if c.JobID == job.ID {
					candidate = c
				}
			}
			require.Equal(t, job.UserID, candidate.UserID)
			_, err = db.New(pool).GetJob(t.Context(), db.GetJobParams{ID: job.ID, UserID: job.UserID})
			require.Error(t, err)
			wrongUser, err := repairs.RepairUpload(reconcileUser(t, pool), candidate)
			require.NoError(t, err)
			require.Empty(t, wrongUser.Rule)

			tx, err := pool.Begin(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(ctx) }()
			_, err = tx.Exec(ctx, tc.changed, job.ID)
			require.NoError(t, err)
			lockCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			locked, err := repairs.RepairUpload(lockCtx, candidate)
			require.NoError(t, err)
			require.Empty(t, locked.Rule, "a locked upload must be skipped")
			require.NoError(t, tx.Commit(ctx))

			changed, err := repairs.RepairUpload(ctx, candidate)
			require.NoError(t, err)
			require.Empty(t, changed.Rule, "a stale candidate must be skipped")
			row, err := db.New(pool).GetJob(ctx, db.GetJobParams{ID: job.ID, UserID: job.UserID})
			require.NoError(t, err)
			require.Equal(t, tc.want, string(row.Status))
		})
	}
}

func TestIntegrationUploadReconciler_SkipsRiverRowInUse(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	repairs := store.NewUploadReconcileStore(pool)
	ctx := reconcileUser(t, pool)
	job := seedReconcileUpload(t, ctx, pool, reconcileFixture{"processing", "discarded", `{}`})
	candidate := service.UploadReconcileCandidate{JobID: job.ID, UserID: job.UserID, RiverJobID: *job.RiverJobID}

	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT id FROM river_job WHERE id = $1 FOR UPDATE`, job.RiverJobID)
	require.NoError(t, err)
	lockCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	locked, err := repairs.RepairUpload(lockCtx, candidate)
	require.NoError(t, err)
	require.Empty(t, locked.Rule, "a River row in use must be skipped")
	require.NoError(t, tx.Commit(ctx))

	repaired, err := repairs.RepairUpload(ctx, candidate)
	require.NoError(t, err)
	require.Equal(t, "failed", repaired.Rule)
}

func TestIntegrationUploadReconciler_WorkerWritesKeepFlagsConsistent(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	reconciler := newUploadReconciler(t, pool)
	uploads := store.NewItemUploadStore(db.New(pool))

	for _, tc := range []struct {
		name          string
		fixture       reconcileFixture
		flagFirst     bool
		write         func(ctx context.Context, job db.Job) error
		dropRiver     bool
		wantStatus    string
		wantFlagged   bool
		wantConfirmed bool
	}{
		{
			name:    "permanent failure stays failed after River retention",
			fixture: reconcileFixture{"processing", "running", `{}`},
			write: func(ctx context.Context, job db.Job) error {
				return uploads.MarkJobOutcome(ctx, service.MarkJobOutcomeInput{ID: job.ID, Status: service.JobStatusFailed, Message: "gone"})
			},
			dropRiver:     true,
			wantStatus:    "failed",
			wantConfirmed: true,
		},
		{
			name:      "River rerun clears operator flag",
			fixture:   reconcileFixture{"failed", "completed", `{}`},
			flagFirst: true,
			write: func(ctx context.Context, job db.Job) error {
				return uploads.MarkJobProcessing(ctx, job.ID)
			},
			wantStatus: "processing",
		},
		{
			name:      "completion clears operator flag",
			fixture:   reconcileFixture{"failed", "completed", `{}`},
			flagFirst: true,
			write: func(ctx context.Context, job db.Job) error {
				return uploads.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: job.ID, Result: []byte(`{"created_item_id":"saved"}`)})
			},
			wantStatus: "completed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := reconcileUser(t, pool)
			job := seedReconcileUpload(t, ctx, pool, tc.fixture)
			if tc.flagFirst {
				require.NoError(t, reconciler.RunOnce(t.Context()))
				flagged, err := db.New(pool).GetJob(ctx, db.GetJobParams{ID: job.ID, UserID: job.UserID})
				require.NoError(t, err)
				require.True(t, flagged.NeedsOperatorAt.Valid)
			}

			require.NoError(t, tc.write(ctx, job))
			if tc.dropRiver {
				_, err := pool.Exec(ctx, `DELETE FROM river_job WHERE id = $1`, job.RiverJobID)
				require.NoError(t, err)
				require.NoError(t, reconciler.RunOnce(t.Context()))
			}

			row, err := db.New(pool).GetJob(ctx, db.GetJobParams{ID: job.ID, UserID: job.UserID})
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, string(row.Status))
			require.Equal(t, tc.wantFlagged, row.NeedsOperatorAt.Valid)
			require.Equal(t, tc.wantFlagged, row.OperatorReason != nil)
			require.Equal(t, tc.wantConfirmed, row.FailureConfirmed)
		})
	}
}

func TestIntegrationUploadReconciler_ConcurrentRepairCommitsOnce(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	ctx := reconcileUser(t, pool)
	seedReconcileUpload(t, ctx, pool, reconcileFixture{"processing", "discarded", `{}`})
	repairs := store.NewUploadReconcileStore(pool)
	candidates, err := repairs.ListUnresolvedUploads(t.Context(), 100)
	require.NoError(t, err)
	require.Len(t, candidates, 1)

	var wg sync.WaitGroup
	wg.Add(2)
	outcomes := make(chan service.UploadReconcileResult, 2)
	errs := make(chan error, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			defer wg.Done()
			<-start
			result, err := store.NewUploadReconcileStore(pool).RepairUpload(ctx, candidates[0])
			outcomes <- result
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(outcomes)
	close(errs)

	for err := range errs {
		require.NoError(t, err)
	}
	var rules []string
	for outcome := range outcomes {
		rules = append(rules, outcome.Rule)
	}
	require.ElementsMatch(t, []string{"failed", ""}, rules)
}

func TestIntegrationUploadReconciler_StartupAndTickWithoutNotifications(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	ctx := reconcileUser(t, pool)
	job := seedReconcileUpload(t, ctx, pool, reconcileFixture{"processing", "discarded", `{}`})

	stop := startUploadReconciler(t, pool, time.Hour)
	awaitReconciledStatus(t, ctx, pool, job, "failed")
	stop()

	job = seedReconcileUpload(t, ctx, pool, reconcileFixture{"processing", "discarded", `{}`})
	stop = startUploadReconciler(t, pool, 50*time.Millisecond)
	awaitReconciledStatus(t, ctx, pool, job, "failed")

	job = seedReconcileUpload(t, ctx, pool, reconcileFixture{"processing", "running", `{}`})
	_, err := pool.Exec(ctx, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, job.RiverJobID)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		row, err := db.New(pool).GetJob(ctx, db.GetJobParams{ID: job.ID, UserID: job.UserID})
		return err == nil && row.OperatorReason != nil && *row.OperatorReason == "river_completed_without_result"
	}, 5*time.Second, 10*time.Millisecond)
	stop()
}

func TestIntegrationUploadReconciler_BoundedPassAndMetrics(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	ctx := reconcileUser(t, pool)
	_, err := pool.Exec(ctx, `WITH river_jobs AS (
		INSERT INTO river_job (kind, args, state, max_attempts, finalized_at)
		SELECT 'gothreads_job', '{}', 'discarded', 3, now() FROM generate_series(1, 501)
		RETURNING id
	)
	INSERT INTO jobs (user_id, kind, status, river_job_id)
	SELECT $1, 'item.analyze_upload', 'processing', id FROM river_jobs`, identity.GetFromContext(ctx).UserID)
	require.NoError(t, err)
	seedReconcileUpload(t, ctx, pool, reconcileFixture{"processing", "", `{}`})
	capped, err := store.NewUploadReconcileStore(pool).ListUnresolvedUploads(t.Context(), 1000)
	require.NoError(t, err)
	require.Equal(t, 100, len(capped), "the cross-user lister must cap every batch at 100")
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	defer func() { require.NoError(t, provider.Shutdown(ctx)) }()
	reconciler, err := service.NewUploadReconciler(service.NewUploadReconcilerInput{
		Store: store.NewUploadReconcileStore(pool), Logger: slog.New(slog.DiscardHandler), Meter: provider.Meter("test"),
	})
	require.NoError(t, err)

	require.NoError(t, reconciler.RunOnce(t.Context()))

	var pending int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE status = 'processing' AND needs_operator_at IS NULL`).Scan(&pending)
	require.NoError(t, err)
	require.Equal(t, 2, pending, "a pass may visit at most five batches of 100")

	require.NoError(t, reconciler.RunOnce(t.Context()))
	require.NoError(t, reconciler.RunOnce(t.Context()))

	var collected metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &collected))
	counters := make(map[string]int64)
	for _, scope := range collected.ScopeMetrics {
		for _, m := range scope.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
				for _, point := range sum.DataPoints {
					counters[m.Name] += point.Value
				}
			}
		}
	}
	require.Equal(t, int64(501), counters["uploads_reconcile_repaired_total"])
	require.Equal(t, int64(1), counters["uploads_reconcile_operator_flagged_total"])
}

func TestIntegrationUploadReconciler_RepairsItemPhotoJobs(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	ctx := reconcileUser(t, pool)
	job := seedReconcileUpload(t, ctx, pool, reconcileFixture{"processing", "discarded", `{}`})
	_, err := pool.Exec(ctx, `UPDATE jobs SET kind = $1 WHERE id = $2`, service.ItemPhotoJobKind, job.ID)
	require.NoError(t, err)

	require.NoError(t, newUploadReconciler(t, pool).RunOnce(t.Context()))

	row, err := db.New(pool).GetJob(ctx, db.GetJobParams{ID: job.ID, UserID: job.UserID})
	require.NoError(t, err)
	require.Equal(t, "failed", string(row.Status))
}

func startUploadReconciler(t *testing.T, pool *pgxpool.Pool, interval time.Duration) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	reconciler := newUploadReconciler(t, pool)
	go func() {
		defer close(done)
		jobs.RunReconciler(ctx, interval, reconciler)
	}()
	stop := func() {
		t.Helper()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("reconciler did not stop")
		}
	}
	t.Cleanup(stop)
	return stop
}

func awaitReconciledStatus(t *testing.T, ctx context.Context, pool *pgxpool.Pool, job db.Job, status string) {
	t.Helper()
	require.Eventually(t, func() bool {
		row, err := db.New(pool).GetJob(ctx, db.GetJobParams{ID: job.ID, UserID: job.UserID})
		return err == nil && string(row.Status) == status
	}, 5*time.Second, 10*time.Millisecond)
}

func newUploadReconciler(t *testing.T, pool *pgxpool.Pool) *service.UploadReconciler {
	t.Helper()
	reconciler, err := service.NewUploadReconciler(service.NewUploadReconcilerInput{
		Store: store.NewUploadReconcileStore(pool), Logger: slog.New(slog.DiscardHandler), Meter: noop.NewMeterProvider().Meter("test"),
	})
	require.NoError(t, err)
	return reconciler
}

func reconcileUser(t *testing.T, pool *pgxpool.Pool) context.Context {
	t.Helper()
	return identity.SetInContext(t.Context(), identity.User{UserID: createUser(t, pool), IsAuthenticated: true})
}

type reconcileFixture struct {
	appStatus, riverState, payload string
}

func seedReconcileUpload(t *testing.T, ctx context.Context, pool *pgxpool.Pool, f reconcileFixture) db.Job {
	t.Helper()
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(ctx)) })

	var riverID *int64
	if f.riverState != "" {
		err := tx.QueryRow(ctx, `INSERT INTO river_job (kind, args, state, max_attempts, finalized_at)
			VALUES ('gothreads_job', '{}', $1::river_job_state, 3,
				CASE WHEN $1::river_job_state IN ('completed', 'cancelled', 'discarded') THEN now() END) RETURNING id`, f.riverState).Scan(&riverID)
		require.NoError(t, err)
	}
	queries := db.New(tx)
	job, err := queries.CreateJob(ctx, db.CreateJobParams{
		UserID: identity.GetFromContext(ctx).UserID, Kind: service.ItemImportLinkJobKind, Status: db.JobStatus(f.appStatus), Payload: []byte(f.payload),
		FailureConfirmed: f.appStatus == "failed" && f.riverState == "",
	})
	require.NoError(t, err)
	if riverID != nil {
		job, err = queries.SetJobQueued(ctx, db.SetJobQueuedParams{ID: job.ID, RiverJobID: riverID})
		require.NoError(t, err)
	}
	require.NoError(t, tx.Commit(ctx))
	return job
}
