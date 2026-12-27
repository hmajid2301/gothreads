package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

const (
	JobKind         = "app_job"
	EnvelopeVersion = 1
)

type Store struct {
	client *river.Client[pgx.Tx]
}

type EnqueueInput struct {
	Kind          string
	Payload       any
	Metadata      map[string]any
	UserID        string
	CorrelationID string
	DedupKey      string
	Options       EnqueueOptions
}

type EnqueueOptions struct {
	Queue         string
	Priority      int
	MaxAttempts   int
	ScheduledAt   time.Time
	UniqueByQueue bool
	UniquePeriod  time.Duration
	UniqueStates  []rivertype.JobState
}

type EnqueueResult struct {
	JobID                    int64
	UniqueSkippedAsDuplicate bool
}

type CancelResult struct {
	JobID int64
	State rivertype.JobState
}

type JobArgs struct {
	Version       int             `json:"version"`
	JobKind       string          `json:"kind"`
	Payload       json.RawMessage `json:"payload"`
	Metadata      map[string]any  `json:"metadata,omitempty"`
	UserID        string          `json:"user_id,omitempty"`
	CorrelationID string          `json:"correlation_id,omitempty"`
	DedupKey      string          `json:"dedup_key,omitempty" river:"unique"`
}

func (JobArgs) Kind() string { return JobKind }

func New(pool *pgxpool.Pool) (*Store, error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, river.WorkFunc(func(context.Context, *river.Job[JobArgs]) error {
		return fmt.Errorf("app queue store worker should never run")
	}))

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Schema:  "public",
		Workers: workers,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create river client: %w", err)
	}

	return &Store{client: client}, nil
}

func (s *Store) Enqueue(ctx context.Context, input EnqueueInput) (EnqueueResult, error) {
	args, opts, err := InsertParams(input)
	if err != nil {
		return EnqueueResult{}, err
	}

	res, err := s.client.Insert(ctx, args, opts)
	if err != nil {
		return EnqueueResult{}, fmt.Errorf("failed to insert river job: %w", err)
	}

	return EnqueueResult{
		JobID:                    res.Job.ID,
		UniqueSkippedAsDuplicate: res.UniqueSkippedAsDuplicate,
	}, nil
}

func (s *Store) EnqueueTx(ctx context.Context, tx pgx.Tx, input EnqueueInput) (EnqueueResult, error) {
	args, opts, err := InsertParams(input)
	if err != nil {
		return EnqueueResult{}, err
	}

	res, err := s.client.InsertTx(ctx, tx, args, opts)
	if err != nil {
		return EnqueueResult{}, fmt.Errorf("failed to insert river job in transaction: %w", err)
	}

	return EnqueueResult{
		JobID:                    res.Job.ID,
		UniqueSkippedAsDuplicate: res.UniqueSkippedAsDuplicate,
	}, nil
}

func (s *Store) Cancel(ctx context.Context, jobID int64) (CancelResult, error) {
	job, err := s.client.JobCancel(ctx, jobID)
	if err != nil {
		return CancelResult{}, fmt.Errorf("failed to cancel river job %d: %w", jobID, err)
	}

	return CancelResult{JobID: job.ID, State: job.State}, nil
}

type CancelTxInput struct {
	Tx    pgx.Tx
	JobID int64
}

func (s *Store) CancelTx(ctx context.Context, in CancelTxInput) error {
	_, err := s.client.JobCancelTx(ctx, in.Tx, in.JobID)
	if err != nil && !errors.Is(err, rivertype.ErrNotFound) {
		return fmt.Errorf("failed to cancel river job %d: %w", in.JobID, err)
	}
	return nil
}

func InsertParams(input EnqueueInput) (*JobArgs, *river.InsertOpts, error) {
	if input.Kind == "" {
		return nil, nil, fmt.Errorf("failed to validate job kind: kind is required")
	}

	payload, err := json.Marshal(input.Payload)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to marshal job payload for %q: %w", input.Kind, err)
	}

	args := &JobArgs{
		Version:       EnvelopeVersion,
		JobKind:       input.Kind,
		Payload:       payload,
		Metadata:      input.Metadata,
		UserID:        input.UserID,
		CorrelationID: input.CorrelationID,
		DedupKey:      input.DedupKey,
	}

	opts := &river.InsertOpts{
		Queue:       input.Options.Queue,
		Priority:    input.Options.Priority,
		MaxAttempts: input.Options.MaxAttempts,
		ScheduledAt: input.Options.ScheduledAt,
	}
	if input.DedupKey != "" {
		opts.UniqueOpts = river.UniqueOpts{
			ByArgs:   true,
			ByQueue:  input.Options.UniqueByQueue,
			ByPeriod: input.Options.UniquePeriod,
			ByState:  input.Options.UniqueStates,
		}
	}

	return args, opts, nil
}
