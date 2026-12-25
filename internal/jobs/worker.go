package jobs

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type WorkerConfig struct {
	// ExtraQueues adds feature-gated queues, e.g. the single-worker embed queue.
	ExtraQueues map[string]int
	Plugins     []rivertype.Plugin
}

func NewWorkerClient(pool *pgxpool.Pool, handler *JobHandler, cfg WorkerConfig) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, river.WorkFunc(func(ctx context.Context, job *river.Job[storequeue.JobArgs]) error {
		ctx = service.ContextWithJobAttempt(ctx, service.JobAttempt{Attempt: job.Attempt, MaxAttempts: job.MaxAttempts})
		return handler.Work(ctx, job.Args)
	}))

	queues := map[string]river.QueueConfig{
		"ai":               {MaxWorkers: 10},
		river.QueueDefault: {MaxWorkers: 2},
	}
	for name, maxWorkers := range cfg.ExtraQueues {
		queues[name] = river.QueueConfig{MaxWorkers: maxWorkers}
	}
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Schema:  "public",
		Queues:  queues,
		Workers: workers,
		Plugins: cfg.Plugins,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create river worker client: %w", err)
	}

	return client, nil
}
