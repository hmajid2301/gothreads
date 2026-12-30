package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/gofrs/uuid/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"gothreads/internal/identity"
)

const (
	uploadObjectBatchSize  = 100
	uploadObjectMaxBatches = 5
)

type UploadObjectWork struct {
	Key    string
	UserID uuid.UUID
	Work   string
}

type UploadObjectCleanerStore interface {
	ListUploadObjectWork(ctx context.Context, batch int32) ([]UploadObjectWork, error)
	SettleOrphanUploadCandidate(ctx context.Context, key string) (UploadObjectState, error)
	ClaimExpiredUploadOriginal(ctx context.Context, key string) (bool, error)
	SpareReferencedUploadObject(ctx context.Context, key string) (bool, error)
	MarkUploadObjectDeleted(ctx context.Context, key string) error
	RecordUploadObjectDeleteFailure(ctx context.Context, key string, deleteErr error) error
}

type NewUploadObjectCleanerInput struct {
	Store   UploadObjectCleanerStore
	Objects ImageStorage
	Logger  *slog.Logger
	Meter   metric.Meter
}

type UploadObjectCleaner struct {
	store    UploadObjectCleanerStore
	objects  ImageStorage
	logger   *slog.Logger
	deleted  metric.Int64Counter
	claimed  metric.Int64Counter
	failures metric.Int64Counter
}

func NewUploadObjectCleaner(in NewUploadObjectCleanerInput) (*UploadObjectCleaner, error) {
	c := &UploadObjectCleaner{store: in.Store, objects: in.Objects, logger: in.Logger}
	var err error
	if c.deleted, err = in.Meter.Int64Counter("uploads_objects_deleted_total"); err != nil {
		return nil, fmt.Errorf("failed to create upload object delete counter: %w", err)
	}
	if c.claimed, err = in.Meter.Int64Counter("uploads_objects_orphan_settled_total"); err != nil {
		return nil, fmt.Errorf("failed to create upload object orphan counter: %w", err)
	}
	if c.failures, err = in.Meter.Int64Counter("uploads_objects_errors_total"); err != nil {
		return nil, fmt.Errorf("failed to create upload object error counter: %w", err)
	}
	return c, nil
}

func (c *UploadObjectCleaner) RunOnce(ctx context.Context) error {
	var errs []error
	for range uploadObjectMaxBatches {
		if err := ctx.Err(); err != nil {
			return err
		}
		work, err := c.store.ListUploadObjectWork(ctx, uploadObjectBatchSize)
		if err != nil {
			if ctx.Err() == nil {
				c.failures.Add(ctx, 1, metric.WithAttributes(attribute.String("stage", "list")))
				c.logger.ErrorContext(ctx, "failed to list upload object work", slog.Any("error", err))
			}
			return err
		}
		progressed := false
		for _, w := range work {
			if err := ctx.Err(); err != nil {
				return err
			}
			done, err := c.process(ctx, w)
			if err != nil {
				errs = append(errs, err)
			}
			progressed = progressed || done
		}
		if len(work) < uploadObjectBatchSize || !progressed {
			break
		}
	}
	return errors.Join(errs...)
}

func (c *UploadObjectCleaner) process(ctx context.Context, w UploadObjectWork) (bool, error) {
	userCtx := identity.SetInContext(ctx, identity.User{UserID: w.UserID, IsAuthenticated: true})
	logger := c.logger.With("key", w.Key, "user_id", w.UserID, "work", w.Work)
	if w.Work == "expired_original" {
		claimed, err := c.store.ClaimExpiredUploadOriginal(userCtx, w.Key)
		if err != nil {
			return false, c.fail(ctx, logger, "expire", err)
		}
		if !claimed {
			return false, nil
		}
		c.claimed.Add(ctx, 1, metric.WithAttributes(attribute.String("state", "expired")))
		logger.InfoContext(ctx, "claimed expired upload original")
	}
	if w.Work == "orphan" {
		state, err := c.store.SettleOrphanUploadCandidate(userCtx, w.Key)
		if err != nil {
			return false, c.fail(ctx, logger, "orphan", err)
		}
		if state == "" {
			return false, nil
		}
		c.claimed.Add(ctx, 1, metric.WithAttributes(attribute.String("state", string(state))))
		logger.InfoContext(ctx, "settled orphan upload candidate", "state", state)
		if state != UploadObjectClaimedForDelete {
			return true, nil
		}
	}

	spared, err := c.store.SpareReferencedUploadObject(userCtx, w.Key)
	if err != nil {
		return false, c.fail(ctx, logger, "spare", err)
	}
	if spared {
		logger.WarnContext(ctx, "kept claimed upload object that a row still uses")
		return true, nil
	}

	if err := c.objects.DeleteImage(userCtx, w.Key); err != nil {
		if recordErr := c.store.RecordUploadObjectDeleteFailure(userCtx, w.Key, err); recordErr != nil {
			err = errors.Join(err, recordErr)
		}
		return false, c.fail(ctx, logger, "delete", err)
	}
	if err := c.store.MarkUploadObjectDeleted(userCtx, w.Key); err != nil {
		return false, c.fail(ctx, logger, "mark_deleted", err)
	}
	c.deleted.Add(ctx, 1)
	logger.InfoContext(ctx, "deleted upload object")
	return true, nil
}

func (c *UploadObjectCleaner) fail(ctx context.Context, logger *slog.Logger, stage string, err error) error {
	if ctx.Err() == nil {
		c.failures.Add(ctx, 1, metric.WithAttributes(attribute.String("stage", stage)))
		logger.WarnContext(ctx, "failed to clean upload object", "stage", stage, slog.Any("error", err))
	}
	return fmt.Errorf("failed to clean upload object %s: %w", stage, err)
}
