package jobs

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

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
	Periodic    []Periodic
	Plugins     []rivertype.Plugin
	Timeouts    map[string]time.Duration
	Retries     map[string][]time.Duration
}

type appWorker struct {
	river.WorkerDefaults[storequeue.JobArgs]
	handler  *JobHandler
	timeouts map[string]time.Duration
	retries  map[string][]time.Duration
	now      func() time.Time
}

func (w *appWorker) Work(ctx context.Context, job *river.Job[storequeue.JobArgs]) error {
	ctx = service.ContextWithJobAttempt(ctx, service.JobAttempt{Attempt: job.Attempt, MaxAttempts: job.MaxAttempts, CreatedAt: job.CreatedAt, JobID: job.ID})
	err := w.handler.Work(ctx, job.Args)
	if errors.Is(err, service.ErrJobCancelled) {
		return river.JobCancel(err)
	}
	if err == nil && errors.Is(ctx.Err(), context.Canceled) {
		switch job.Args.JobKind {
		case service.OutfitSuggestJobKind, service.OutfitRateJobKind, service.ItemFitJobKind, service.BuyCheckJobKind:
			// River needs a non-nil error to distinguish cancellation or shutdown from success.
			return ctx.Err()
		}
	}
	return err
}

func (w *appWorker) NextRetry(job *river.Job[storequeue.JobArgs]) time.Time {
	delays := w.retries[job.Args.JobKind]
	if len(delays) == 0 {
		return time.Time{}
	}
	delay := delays[min(max(job.Attempt, 1), len(delays))-1]
	jitter := time.Duration(rand.Int64N(int64(delay/10) + 1))
	return w.now().Add(delay + jitter)
}

func (w *appWorker) Timeout(job *river.Job[storequeue.JobArgs]) time.Duration {
	return w.timeouts[job.Args.JobKind]
}

func NewWorkerClient(pool *pgxpool.Pool, handler *JobHandler, cfg WorkerConfig) (*river.Client[pgx.Tx], error) {
	specs, err := periodicJobs(cfg.Periodic)
	if err != nil {
		return nil, err
	}
	periodic := make([]*river.PeriodicJob, 0, len(specs))
	for i, spec := range specs {
		handler.RegisterSystem(spec.ID, cfg.Periodic[i].Processor)
		periodic = append(periodic, spec.riverJob())
	}

	workers := river.NewWorkers()
	river.AddWorker[storequeue.JobArgs](workers, &appWorker{handler: handler, timeouts: cfg.Timeouts, retries: cfg.Retries, now: time.Now})

	client, err := river.NewClient(riverpgxv5.New(pool), riverConfig(cfg, workers, periodic))
	if err != nil {
		return nil, fmt.Errorf("failed to create river worker client: %w", err)
	}

	return client, nil
}

func riverConfig(cfg WorkerConfig, workers *river.Workers, periodic []*river.PeriodicJob) *river.Config {
	queues := map[string]river.QueueConfig{
		"ai":               {MaxWorkers: 10},
		river.QueueDefault: {MaxWorkers: 2},
	}
	for name, maxWorkers := range cfg.ExtraQueues {
		queues[name] = river.QueueConfig{MaxWorkers: maxWorkers}
	}
	return &river.Config{
		Schema:       "public",
		Queues:       queues,
		Workers:      workers,
		Plugins:      cfg.Plugins,
		PeriodicJobs: periodic,
	}
}
