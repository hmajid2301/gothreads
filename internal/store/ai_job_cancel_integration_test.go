package store_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
		cancelled                                   bool
	}{
		{name: "owner cancels suggestion", kind: service.OutfitSuggestJobKind, user: owner, status: service.JobStatusProcessing, cancelled: true},
		{name: "wrong user", kind: service.OutfitSuggestJobKind, user: other, status: service.JobStatusProcessing, wantErr: service.ErrNotFound},
		{name: "RLS rejects a different actor even with the owner's ID", kind: service.OutfitSuggestJobKind, actor: other, user: owner, status: service.JobStatusProcessing, wantErr: service.ErrNotFound},
		{name: "wrong outfit", kind: service.OutfitRateJobKind, user: owner, status: service.JobStatusQueued, jobResource: resource, requestedResource: wrongResource, wantErr: service.ErrNotFound},
		{name: "wrong want", kind: service.BuyCheckJobKind, user: owner, status: service.JobStatusQueued, requestedResource: wrongResource, wantErr: service.ErrNotFound},
		{name: "buy check uses payload resource", kind: service.BuyCheckJobKind, user: owner, status: service.JobStatusQueued, requestedResource: resource, cancelled: true},
		{name: "completed unchanged", kind: service.OutfitRateJobKind, user: owner, status: service.JobStatusCompleted, jobResource: resource, requestedResource: resource},
		{name: "failed unchanged", kind: service.OutfitRateJobKind, user: owner, status: service.JobStatusFailed, jobResource: resource, requestedResource: resource},
		{name: "other kinds cannot be cancelled", kind: service.ItemAnalyzeUploadJobKind, user: owner, status: service.JobStatusQueued, wantErr: service.ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: owner, Kind: tt.kind, Status: tt.status, ResourceID: tt.jobResource, Payload: []byte(fmt.Sprintf(`{"want_id":%q}`, resource))})
			require.NoError(t, err)
			riverJob, err := queue.Enqueue(ctx, storequeue.EnqueueInput{Kind: tt.kind, UserID: owner.String()})
			require.NoError(t, err)
			job, err = jobs.SetJobQueued(ctx, job.ID, riverJob.JobID)
			require.NoError(t, err)

			actor := tt.actor
			if actor == uuid.Nil {
				actor = tt.user
			}
			err = cancel.CancelAIJob(authContext(t.Context(), actor), service.CancelAIJobInput{ID: job.ID, UserID: tt.user, ResourceID: tt.requestedResource, Kind: tt.kind})

			require.ErrorIs(t, err, tt.wantErr)
			updated, err := jobs.GetJob(ctx, owner, job.ID)
			require.NoError(t, err)
			var state string
			require.NoError(t, pool.QueryRow(ctx, `SELECT state FROM river_job WHERE id = $1`, riverJob.JobID).Scan(&state))
			if tt.cancelled {
				assert.Equal(t, "cancelled", state)
				assert.Equal(t, service.JobStatusCancelled, updated.Status)
				assert.Contains(t, string(updated.Payload), `"ai_dismissed": true`)
				return
			}
			assert.Equal(t, "available", state)
			assert.Equal(t, job, updated)
		})
	}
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
