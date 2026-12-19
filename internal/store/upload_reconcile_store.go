package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type UploadReconcileStore struct {
	pool *pgxpool.Pool
}

func NewUploadReconcileStore(pool *pgxpool.Pool) *UploadReconcileStore {
	return &UploadReconcileStore{pool: pool}
}

func (s *UploadReconcileStore) ListUnresolvedUploads(ctx context.Context, batch int32) ([]service.UploadReconcileCandidate, error) {
	rows, err := s.pool.Query(ctx, `SELECT job_id, user_id, COALESCE(river_job_id, 0), COALESCE(river_state, '')
		FROM public.list_unresolved_upload_jobs($1)`, batch)
	if err != nil {
		return nil, fmt.Errorf("failed to query unresolved uploads: %w", err)
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[service.UploadReconcileCandidate])
	if err != nil {
		return nil, fmt.Errorf("failed to read unresolved uploads: %w", err)
	}
	return candidates, nil
}

func (s *UploadReconcileStore) RepairUpload(ctx context.Context, in service.UploadReconcileCandidate) (service.UploadReconcileResult, error) {
	var result service.UploadReconcileResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		_, err := q.LockUnresolvedUploadJob(ctx, db.LockUnresolvedUploadJobParams{
			JobID: in.JobID, UserID: in.UserID, RiverJobID: in.RiverJobID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed to lock upload for reconciliation: %w", err)
		}

		if in.RiverJobID != 0 {
			result.RiverState, err = q.LockUploadRiverState(ctx, in.RiverJobID)
			if errors.Is(err, pgx.ErrNoRows) {
				// The FK is still set, so a missing lock means River is busy.
				return nil
			}
			if err != nil {
				return fmt.Errorf("failed to lock associated River job: %w", err)
			}
		}
		result.Rule, err = q.ApplyUploadReconcileRule(ctx, db.ApplyUploadReconcileRuleParams{
			JobID: in.JobID, RiverState: result.RiverState,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("failed to apply upload reconciliation rule: %w", err)
		}
		return nil
	})
	if err != nil {
		return service.UploadReconcileResult{}, fmt.Errorf("failed to reconcile upload transaction: %w", err)
	}
	return result, nil
}
