package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gothreads/internal/identity"
)

const (
	importCleanupEvery = time.Hour
	importCleanupBatch = 200
)

type ImportCleaner struct {
	store   ImportStore
	objects ImportObjects
	logger  *slog.Logger
	now     func() time.Time

	mu      sync.Mutex
	lastRun time.Time
}

type NewImportCleanerInput struct {
	Store   ImportStore
	Objects ImportObjects
	Logger  *slog.Logger
	Now     func() time.Time
}

func NewImportCleaner(in NewImportCleanerInput) *ImportCleaner {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	return &ImportCleaner{store: in.Store, objects: in.Objects, logger: in.Logger, now: now}
}

func (c *ImportCleaner) RunOnce(ctx context.Context) error {
	c.mu.Lock()
	if !c.lastRun.IsZero() && c.now().Sub(c.lastRun) < importCleanupEvery {
		c.mu.Unlock()
		return nil
	}
	c.lastRun = c.now()
	c.mu.Unlock()

	tasks, err := c.store.ListImportCleanup(ctx, importCleanupBatch)
	if err != nil {
		c.logger.ErrorContext(ctx, "failed to list import cleanup", slog.Any("error", err))
		return err
	}
	var errs []error
	for _, task := range tasks {
		userCtx := identity.SetInContext(ctx, identity.User{UserID: task.UserID, IsAuthenticated: true})
		if err := c.clean(userCtx, task); err != nil {
			c.logger.WarnContext(ctx, "failed to clean up import", slog.String("import_id", task.ID.String()), slog.String("work", string(task.Work)), slog.Any("error", err))
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *ImportCleaner) clean(ctx context.Context, task ImportCleanupTask) error {
	imp, err := c.store.GetImport(ctx, task.ID)
	if err != nil {
		return err
	}
	switch task.Work {
	case ImportCleanupStuckRunning:
		failed, err := c.store.FailStuckImport(ctx, task.ID)
		if err != nil || !failed || imp.ZipKey == "" {
			return err
		}
		if _, err := c.objects.DeleteKeys(ctx, []string{imp.ZipKey}); err != nil {
			return fmt.Errorf("failed to delete staged import: %w", err)
		}
		return nil
	case ImportCleanupStaleUpload:
		if imp.ZipKey != "" {
			if _, err := c.objects.DeleteKeys(ctx, []string{imp.ZipKey}); err != nil {
				return fmt.Errorf("failed to delete staged import: %w", err)
			}
		}
		return c.store.DeleteStaleImport(ctx, task.ID)
	case ImportCleanupExpiredBackup:
		if _, err := c.objects.DeleteKeys(ctx, []string{imp.BackupKey}); err != nil {
			return fmt.Errorf("failed to delete expired backup: %w", err)
		}
		return c.store.ClearImportBackup(ctx, task.ID)
	default:
		return nil
	}
}
