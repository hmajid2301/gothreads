package jobs

import (
	"context"
	"time"
)

type Pass interface {
	RunOnce(ctx context.Context) error
}

func RunReconciler(ctx context.Context, interval time.Duration, passes ...Pass) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		for _, pass := range passes {
			_ = pass.RunOnce(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
