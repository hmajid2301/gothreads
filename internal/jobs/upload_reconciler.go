package jobs

import (
	"context"
	"time"

	"gothreads/internal/service"
)

func RunReconciler(ctx context.Context, reconciler *service.UploadReconciler, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		_ = reconciler.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
