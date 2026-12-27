package store_test

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationCancelAIJobScopeAndTerminalStates(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	jobs := store.NewItemUploadStore(db.New(pool))
	owner, other := createUser(t, pool), createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	cancel := store.NewAIJobCancellation(pool, queue)
	resource, wrongResource := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	tests := []struct {
		name, kind, status                          string
		actor, user, jobResource, requestedResource uuid.UUID
		wantErr                                     error
		riverState                                  string
		cancelled, dismissed                        bool
	}{
		{name: "owner cancels suggestion", kind: service.OutfitSuggestJobKind, user: owner, status: service.JobStatusProcessing, cancelled: true},
		{name: "wrong user", kind: service.OutfitSuggestJobKind, user: other, status: service.JobStatusProcessing, wantErr: service.ErrNotFound},
		{name: "RLS rejects a different actor even with the owner's ID", kind: service.OutfitSuggestJobKind, actor: other, user: owner, status: service.JobStatusProcessing, wantErr: service.ErrNotFound},
		{name: "wrong outfit", kind: service.OutfitRateJobKind, user: owner, status: service.JobStatusQueued, jobResource: resource, requestedResource: wrongResource, wantErr: service.ErrNotFound},
		{name: "wrong want", kind: service.BuyCheckJobKind, user: owner, status: service.JobStatusQueued, requestedResource: wrongResource, wantErr: service.ErrNotFound},
		{name: "buy check uses payload resource", kind: service.BuyCheckJobKind, user: owner, status: service.JobStatusQueued, requestedResource: resource, cancelled: true},
		{name: "completed result dismissed, status unchanged", kind: service.OutfitRateJobKind, user: owner, status: service.JobStatusCompleted, jobResource: resource, requestedResource: resource, riverState: "completed", dismissed: true},
		{name: "failed while River retries", kind: service.OutfitRateJobKind, user: owner, status: service.JobStatusFailed, jobResource: resource, requestedResource: resource, riverState: "retryable", cancelled: true},
		{name: "failed and River discarded, status unchanged", kind: service.OutfitRateJobKind, user: owner, status: service.JobStatusFailed, jobResource: resource, requestedResource: resource, riverState: "discarded", dismissed: true},
		{name: "failed without a River job, status unchanged", kind: service.OutfitRateJobKind, user: owner, status: service.JobStatusFailed, jobResource: resource, requestedResource: resource, riverState: "absent", dismissed: true},
		{name: "other kinds cannot be cancelled", kind: service.ItemAnalyzeUploadJobKind, user: owner, status: service.JobStatusQueued, wantErr: service.ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: owner, Kind: tt.kind, Status: tt.status, ResourceID: tt.jobResource, Payload: []byte(fmt.Sprintf(`{"want_id":%q}`, resource))})
			require.NoError(t, err)
			state := tt.riverState
			if state == "" {
				state = "available"
			}
			if state != "absent" {
				riverJob, err := queue.Enqueue(ctx, storequeue.EnqueueInput{Kind: tt.kind, UserID: owner.String()})
				require.NoError(t, err)
				job, err = jobs.SetJobQueued(ctx, job.ID, riverJob.JobID)
				require.NoError(t, err)
				_, err = pool.Exec(ctx, `UPDATE river_job SET state = $2::river_job_state, finalized_at = CASE WHEN $2 IN ('completed', 'discarded') THEN now() END WHERE id = $1`, riverJob.JobID, state)
				require.NoError(t, err)
			}
			if tt.status == service.JobStatusCompleted {
				require.NoError(t, jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: job.ID, Result: []byte(`{"score":8}`), ResourceID: resource, ResourceType: "outfit"}))
				job, err = jobs.GetJob(ctx, owner, job.ID)
				require.NoError(t, err)
			}

			actor := tt.actor
			if actor == uuid.Nil {
				actor = tt.user
			}
			err = cancel.CancelAIJob(authContext(t.Context(), actor), service.CancelAIJobInput{ID: job.ID, UserID: tt.user, ResourceID: tt.requestedResource, Kind: tt.kind})

			require.ErrorIs(t, err, tt.wantErr)
			updated, err := jobs.GetJob(ctx, owner, job.ID)
			require.NoError(t, err)
			wantStatus := job.Status
			if tt.cancelled {
				state = "cancelled"
				wantStatus = service.JobStatusCancelled
			}
			if job.HasRiverJob {
				var gotState string
				require.NoError(t, pool.QueryRow(ctx, `SELECT state FROM river_job WHERE id = $1`, job.RiverJobID).Scan(&gotState))
				assert.Equal(t, state, gotState)
			}
			assert.Equal(t, wantStatus, updated.Status)
			assert.Equal(t, job.Result, updated.Result)
			if tt.cancelled || tt.dismissed {
				assert.Contains(t, string(updated.Payload), `"ai_dismissed": true`)
			} else {
				assert.Equal(t, job, updated)
			}
		})
	}
}

func TestIntegrationCancelledBuyCheckHidesOlderFailure(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	jobs := store.NewItemUploadStore(db.New(pool))
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	wantID := uuid.Must(uuid.NewV7())
	attempt := service.CreateJobInput{UserID: owner, Kind: service.BuyCheckJobKind, Status: service.JobStatusFailed, ResourceID: wantID, Payload: []byte(`{}`)}
	_, err := jobs.CreateJob(ctx, attempt)
	require.NoError(t, err)
	attempt.Status = service.JobStatusProcessing
	latest, err := jobs.CreateJob(ctx, attempt)
	require.NoError(t, err)

	require.NoError(t, store.NewAIJobCancellation(pool, nil).CancelAIJob(ctx, service.CancelAIJobInput{ID: latest.ID, UserID: owner, Kind: service.BuyCheckJobKind, ResourceID: wantID}))
	rows, err := jobs.ListBuyCheckJobs(ctx, []uuid.UUID{wantID})

	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, latest.ID, rows[0].Job.ID)
	assert.Equal(t, service.JobStatusCancelled, rows[0].Job.Status)
}

func TestIntegrationCancelledJobMigrationDownWithForcedRLS(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	gothreadstest.MigrateDownTo(t, pool, 20261227140000)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	jobs := store.NewItemUploadStore(db.New(pool))
	job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: owner, Kind: service.OutfitSuggestJobKind, Status: service.JobStatusCancelled, Payload: []byte(`{}`)})
	require.NoError(t, err)
	dbOwner := gothreadstest.OwnerPool(t, pool)
	_, err = dbOwner.Exec(t.Context(), `ALTER TABLE jobs OWNER TO pgtdbuser; ALTER TABLE goose_db_version OWNER TO pgtdbuser;`)
	require.NoError(t, err)
	ownerURL, err := url.Parse(dbOwner.Config().ConnString())
	require.NoError(t, err)
	params := ownerURL.Query()
	params.Set("role", "pgtdbuser")
	ownerURL.RawQuery = params.Encode()
	nonSuperuser, err := pgxpool.New(t.Context(), ownerURL.String())
	require.NoError(t, err)
	t.Cleanup(nonSuperuser.Close)

	gothreadstest.MigrateDownTo(t, nonSuperuser, 20261227130100)

	updated, err := jobs.GetJob(ctx, owner, job.ID)
	require.NoError(t, err)
	assert.Equal(t, service.JobStatusFailed, updated.Status)
	assert.Equal(t, "Cancelled", updated.ErrorMessage)
	assert.Contains(t, string(updated.Payload), `"ai_dismissed": true`)
	var forced bool
	require.NoError(t, dbOwner.QueryRow(t.Context(), `SELECT relforcerowsecurity FROM pg_class WHERE oid = 'jobs'::regclass`).Scan(&forced))
	assert.True(t, forced)
}

func TestIntegrationCancelAIJobRollsBackOnQueueError(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	jobs := store.NewItemUploadStore(db.New(pool))
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	queue, err := storequeue.New(pool)
	require.NoError(t, err)
	job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: owner, Kind: service.OutfitSuggestJobKind, Status: service.JobStatusPending, Payload: []byte(`{}`)})
	require.NoError(t, err)
	riverJob, err := queue.Enqueue(ctx, storequeue.EnqueueInput{Kind: service.OutfitSuggestJobKind, UserID: owner.String()})
	require.NoError(t, err)
	job, err = jobs.SetJobQueued(ctx, job.ID, riverJob.JobID)
	require.NoError(t, err)
	_, err = gothreadstest.OwnerPool(t, pool).Exec(t.Context(), `
		CREATE FUNCTION reject_river_cancel() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'test queue error' USING ERRCODE = 'check_violation'; END $$;
		CREATE TRIGGER reject_river_cancel BEFORE UPDATE ON river_job FOR EACH ROW
		WHEN (NEW.state = 'cancelled') EXECUTE FUNCTION reject_river_cancel();`)
	require.NoError(t, err)

	err = store.NewAIJobCancellation(pool, queue).CancelAIJob(ctx, service.CancelAIJobInput{ID: job.ID, UserID: owner, Kind: service.OutfitSuggestJobKind})

	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "23514", pgErr.Code)
	unchanged, err := jobs.GetJob(ctx, owner, job.ID)
	require.NoError(t, err)
	require.Equal(t, job, unchanged)
}
