package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	JobStatusRetrying  = "retrying"
	JobStatusNeedsHelp = "needs_help"

	uploadDelayedAfter = 10 * time.Minute
)

var (
	ErrJobPermanent    = errors.New("job cannot succeed by retrying")
	ErrJobNeedsHelp    = errors.New("job needs the user's help")
	ErrJobOutcomeWrite = errors.New("failed to write job outcome")
)

type JobAttempt struct {
	Attempt     int
	MaxAttempts int
	CreatedAt   time.Time
	JobID       int64
}

type jobAttemptKey struct{}

func ContextWithJobAttempt(ctx context.Context, attempt JobAttempt) context.Context {
	return context.WithValue(ctx, jobAttemptKey{}, attempt)
}

func JobCreatedAt(ctx context.Context) time.Time {
	attempt, _ := ctx.Value(jobAttemptKey{}).(JobAttempt)
	return attempt.CreatedAt
}

func JobID(ctx context.Context) int64 {
	attempt, _ := ctx.Value(jobAttemptKey{}).(JobAttempt)
	return attempt.JobID
}

// Without River attempt facts (direct calls), assume this is the last attempt so the outcome is never left retrying.
func willRetry(ctx context.Context) bool {
	attempt, ok := ctx.Value(jobAttemptKey{}).(JobAttempt)
	return ok && attempt.Attempt < attempt.MaxAttempts
}

type MarkJobOutcomeInput struct {
	ID      uuid.UUID
	Status  string
	Message string
}

type uploadOutcomeStore interface {
	MarkJobOutcome(ctx context.Context, input MarkJobOutcomeInput) error
}

func uploadFailureOutcome(ctx context.Context, err error, message string) MarkJobOutcomeInput {
	switch {
	case errors.Is(err, ErrJobNeedsHelp):
		return MarkJobOutcomeInput{Status: JobStatusNeedsHelp, Message: message}
	case !errors.Is(err, ErrJobPermanent) && willRetry(ctx):
		return MarkJobOutcomeInput{Status: JobStatusRetrying}
	default:
		return MarkJobOutcomeInput{Status: JobStatusFailed, Message: message}
	}
}

type recordUploadFailureInput struct {
	jobID   uuid.UUID
	err     error
	message string
}

func recordUploadFailure(ctx context.Context, store uploadOutcomeStore, input recordUploadFailureInput) error {
	outcome := uploadFailureOutcome(ctx, input.err, input.message)
	outcome.ID = input.jobID
	if err := store.MarkJobOutcome(ctx, outcome); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w %s for job %s: %w", ErrJobOutcomeWrite, outcome.Status, input.jobID, errors.Join(err, input.err))
	}
	return input.err
}

func (u ItemUpload) Delayed(now time.Time) bool {
	if u.NeedsOperator && u.Status != ItemUploadStatusCompleted {
		return true
	}
	switch u.Status {
	case ItemUploadStatusQueued, ItemUploadStatusProcessing:
		return now.Sub(u.UpdatedAt) > uploadDelayedAfter
	default:
		return false
	}
}
