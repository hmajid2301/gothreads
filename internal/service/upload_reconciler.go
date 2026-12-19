package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"gothreads/internal/identity"
)

const (
	uploadReconcileBatchSize  = 100
	uploadReconcileMaxBatches = 5
)

type UploadReconcileCandidate struct {
	JobID      uuid.UUID
	UserID     uuid.UUID
	RiverJobID int64
	RiverState string
}

type UploadReconcileResult struct {
	Rule       string
	RiverState string
}

type uploadReconcileStore interface {
	ListUnresolvedUploads(ctx context.Context, batch int32) ([]UploadReconcileCandidate, error)
	RepairUpload(ctx context.Context, in UploadReconcileCandidate) (UploadReconcileResult, error)
}

type NewUploadReconcilerInput struct {
	Store  uploadReconcileStore
	Logger *slog.Logger
	Meter  metric.Meter
}

type UploadReconciler struct {
	store    uploadReconcileStore
	logger   *slog.Logger
	repaired metric.Int64Counter
	flagged  metric.Int64Counter
	failures metric.Int64Counter
	duration metric.Float64Histogram
	backlog  metric.Int64Histogram
}

func NewUploadReconciler(in NewUploadReconcilerInput) (*UploadReconciler, error) {
	r := &UploadReconciler{store: in.Store, logger: in.Logger}
	var err error
	if r.repaired, err = in.Meter.Int64Counter("uploads_reconcile_repaired_total"); err != nil {
		return nil, fmt.Errorf("failed to create upload reconciliation repair counter: %w", err)
	}
	if r.flagged, err = in.Meter.Int64Counter("uploads_reconcile_operator_flagged_total"); err != nil {
		return nil, fmt.Errorf("failed to create upload reconciliation operator flag counter: %w", err)
	}
	if r.failures, err = in.Meter.Int64Counter("uploads_reconcile_errors_total"); err != nil {
		return nil, fmt.Errorf("failed to create upload reconciliation error counter: %w", err)
	}
	if r.duration, err = in.Meter.Float64Histogram("uploads_reconcile_pass_duration", metric.WithUnit("s")); err != nil {
		return nil, fmt.Errorf("failed to create upload reconciliation duration histogram: %w", err)
	}
	if r.backlog, err = in.Meter.Int64Histogram("uploads_reconcile_backlog",
		metric.WithDescription("Candidates in the first reconciliation batch, capped at 100")); err != nil {
		return nil, fmt.Errorf("failed to create upload reconciliation backlog histogram: %w", err)
	}
	return r, nil
}

func (r *UploadReconciler) RunOnce(ctx context.Context) error {
	started := time.Now()
	defer func() { r.duration.Record(ctx, time.Since(started).Seconds()) }()

	var firstErr error
	for batch := range uploadReconcileMaxBatches {
		if err := ctx.Err(); err != nil {
			return err
		}
		candidates, err := r.store.ListUnresolvedUploads(ctx, uploadReconcileBatchSize)
		if err != nil {
			if ctx.Err() == nil {
				r.failures.Add(ctx, 1)
				r.logger.ErrorContext(ctx, "failed to list uploads for reconciliation", slog.Any("error", err))
			}
			return err
		}
		if batch == 0 {
			r.backlog.Record(ctx, int64(len(candidates)))
		}
		changed := false
		for _, candidate := range candidates {
			if err := ctx.Err(); err != nil {
				return err
			}
			result, err := r.reconcile(ctx, candidate)
			if err != nil && firstErr == nil {
				firstErr = err
			}
			changed = changed || result.Rule != ""
		}
		if len(candidates) < uploadReconcileBatchSize || !changed {
			break
		}
	}
	return firstErr
}

func (r *UploadReconciler) reconcile(ctx context.Context, candidate UploadReconcileCandidate) (UploadReconcileResult, error) {
	userCtx := identity.SetInContext(ctx, identity.User{UserID: candidate.UserID, IsAuthenticated: true})
	result, err := r.store.RepairUpload(userCtx, candidate)
	logger := r.logger.With("job_id", candidate.JobID, "user_id", candidate.UserID)
	if err != nil {
		if ctx.Err() == nil {
			r.failures.Add(ctx, 1)
			logger.ErrorContext(ctx, "failed to reconcile upload", "river_state", candidate.RiverState, "rule", "repair_error", slog.Any("error", err))
		}
		return UploadReconcileResult{}, err
	}
	switch result.Rule {
	case "":
	case "river_missing", "river_completed_without_result":
		r.flagged.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", result.Rule)))
		logger.WarnContext(ctx, "upload needs operator review", "river_state", result.RiverState, "rule", result.Rule)
	default:
		r.repaired.Add(ctx, 1, metric.WithAttributes(attribute.String("rule", result.Rule)))
		logger.InfoContext(ctx, "reconciled upload", "river_state", result.RiverState, "rule", result.Rule)
	}
	return result, nil
}
