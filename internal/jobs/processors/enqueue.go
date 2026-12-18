package processors

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

type JobEnqueuer struct {
	pool  *pgxpool.Pool
	store *storequeue.Store
}

func NewJobEnqueuer(pool *pgxpool.Pool, store *storequeue.Store) *JobEnqueuer {
	return &JobEnqueuer{pool: pool, store: store}
}

type dispatchInput struct {
	job      service.CreateJobInput
	replaces uuid.UUID
	args     func(uuid.UUID) storequeue.EnqueueInput
	inTx     func(q *db.Queries, jobID uuid.UUID) error
}

func (d *JobEnqueuer) dispatch(ctx context.Context, input dispatchInput) (service.JobSnapshot, error) {
	var snapshot service.JobSnapshot
	readyToCommit := false
	err := pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		jobs := appstore.NewItemUploadStore(q)
		input.job.Status = service.JobStatusPending
		job, err := jobs.CreateJob(ctx, input.job)
		if err != nil {
			return fmt.Errorf("failed to create app job: %w", err)
		}
		if input.replaces != uuid.Nil {
			n, err := q.ClaimImportRetry(ctx, db.ClaimImportRetryParams{
				ID: input.replaces, UserID: input.job.UserID, RetriedAs: job.ID.String(),
			})
			if err != nil {
				return fmt.Errorf("failed to reserve import retry: %w", err)
			}
			if n == 0 {
				return service.ErrImportNotRetryable
			}
		}
		if input.inTx != nil {
			if err := input.inTx(q, job.ID); err != nil {
				return err
			}
		}
		args := input.args(job.ID)
		args.Kind, args.UserID = input.job.Kind, input.job.UserID.String()
		queued, err := d.store.EnqueueTx(ctx, tx, args)
		if err != nil {
			return err
		}
		if queued.UniqueSkippedAsDuplicate {
			return errors.New("failed to allocate a unique River job")
		}
		snapshot, err = jobs.SetJobQueued(ctx, job.ID, queued.JobID)
		readyToCommit = err == nil
		return err
	})
	if err != nil {
		if readyToCommit && appstore.JobCommitOutcomeUnknown(err) {
			err = errors.Join(service.ErrJobDispatchCommitUnknown, err)
		}
		return service.JobSnapshot{}, fmt.Errorf("failed to dispatch %s job: %w", input.job.Kind, err)
	}
	return snapshot, nil
}
