package processors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

const (
	weatherDailyPriority  = 1
	weatherUserPriority   = 2
	weatherBucketPriority = 3
	weatherFetchAttempts  = 5
	weatherArchiveRetry   = 7 * 24 * time.Hour
	weatherRecentRetry    = 24 * time.Hour
)

var WeatherFetchRetries = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

var weatherUniqueStates = []rivertype.JobState{
	rivertype.JobStateAvailable, rivertype.JobStateCompleted, rivertype.JobStateDiscarded, rivertype.JobStatePending,
	rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
}

type WeatherHistoryPlanner interface {
	Enabled() bool
	Plan(ctx context.Context, in service.WeatherPlanInput) (service.WeatherPlan, error)
	Fetch(ctx context.Context, in service.WeatherFetchInput) (service.WeatherFetchResult, error)
}

type WeatherUserPager interface {
	ActiveUsersAfter(ctx context.Context, after uuid.UUID) ([]uuid.UUID, error)
}

type weatherSweepPayload struct {
	Tick  time.Time `json:"tick"`
	After uuid.UUID `json:"after"`
}

type weatherUserPayload struct {
	Tick time.Time `json:"tick"`
	From time.Time `json:"from,omitzero"`
}

type weatherFetchPayload struct {
	DailyDay time.Time `json:"daily_day"`
	Daily    bool      `json:"daily,omitempty"`
	From     time.Time `json:"from"`
	Through  time.Time `json:"through"`
	Selector string    `json:"selector,omitempty"`
}

type WeatherHistorySweep struct {
	Svc    WeatherHistoryPlanner
	Users  WeatherUserPager
	Queue  UserJobEnqueuer
	Logger *slog.Logger
}

func (p *WeatherHistorySweep) Process(ctx context.Context, raw json.RawMessage) error {
	if !p.Svc.Enabled() {
		return nil
	}
	var in weatherSweepPayload
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &in); err != nil {
			return fmt.Errorf("failed to decode weather sweep payload: %w", err)
		}
	}
	if in.Tick.IsZero() {
		in.Tick = service.JobCreatedAt(ctx).UTC().Truncate(time.Minute)
	}
	if in.Tick.IsZero() {
		return river.JobCancel(errors.New("failed to resolve weather sweep tick"))
	}
	users, err := p.Users.ActiveUsersAfter(ctx, in.After)
	if err != nil {
		return err
	}
	for _, id := range users {
		_, err := p.Queue.Enqueue(ctx, storequeue.EnqueueInput{
			Kind: service.WeatherHistoryUserJobKind, UserID: id.String(), Payload: weatherUserPayload{Tick: in.Tick},
			DedupKey: fmt.Sprintf("%s:%s:%d", service.WeatherHistoryUserJobKind, id, in.Tick.Unix()),
			Options:  storequeue.EnqueueOptions{Queue: service.WeatherHistoryQueue, Priority: weatherUserPriority, UniquePeriod: 48 * time.Hour},
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue weather history user job: %w", err)
		}
	}
	if len(users) > 0 {
		next := weatherSweepPayload{Tick: in.Tick, After: users[len(users)-1]}
		_, err := p.Queue.Enqueue(ctx, storequeue.EnqueueInput{
			Kind: service.WeatherHistorySweepJobKind, Payload: next,
			DedupKey: fmt.Sprintf("%s:%d:%s", service.WeatherHistorySweepJobKind, in.Tick.Unix(), next.After),
			Options:  storequeue.EnqueueOptions{Queue: service.WeatherHistoryQueue, Priority: weatherUserPriority, UniquePeriod: 48 * time.Hour},
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue weather sweep page: %w", err)
		}
	}
	p.Logger.InfoContext(ctx, "weather history sweep page", slog.Int("users", len(users)))
	return nil
}

type WeatherHistoryUser struct {
	Svc    WeatherHistoryPlanner
	Queue  UserJobEnqueuer
	Logger *slog.Logger
}

func (p *WeatherHistoryUser) Process(ctx context.Context, raw json.RawMessage) error {
	if !p.Svc.Enabled() {
		return nil
	}
	var in weatherUserPayload
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("failed to decode weather user payload: %w", err)
	}
	plan, err := p.Svc.Plan(ctx, service.WeatherPlanInput{Tick: in.Tick, From: in.From})
	if err != nil {
		return weatherOutcome(err)
	}
	if plan.Skipped {
		return nil
	}
	userID := identity.GetFromContext(ctx).UserID.String()
	if plan.Daily {
		from := plan.DailyDay.AddDate(0, 0, -2)
		err := p.enqueueFetch(ctx, fetchJob{userID: userID, priority: weatherDailyPriority, period: weatherRecentRetry,
			dedup:   fmt.Sprintf("%s:%s:daily:%s", service.WeatherHistoryFetchJobKind, userID, plan.DailyDay.Format(time.DateOnly)),
			payload: weatherFetchPayload{DailyDay: plan.DailyDay, Daily: true, From: from, Through: plan.DailyDay}})
		if err != nil {
			return err
		}
	}
	for _, b := range plan.Buckets {
		source, period := "recent", weatherRecentRetry
		if b.Archive {
			source, period = "archive", weatherArchiveRetry
		}
		err := p.enqueueFetch(ctx, fetchJob{userID: userID, priority: weatherBucketPriority, period: period,
			dedup:   fmt.Sprintf("%s:%s:%s:%s:%s:%s", service.WeatherHistoryFetchJobKind, userID, source, b.From.Format(time.DateOnly), b.Through.Format(time.DateOnly), b.Selector),
			payload: weatherFetchPayload{DailyDay: plan.DailyDay, From: b.From, Through: b.Through, Selector: b.Selector}})
		if err != nil {
			return err
		}
	}
	if !plan.Next.IsZero() {
		_, err := p.Queue.Enqueue(ctx, storequeue.EnqueueInput{
			Kind: service.WeatherHistoryUserJobKind, UserID: userID, Payload: weatherUserPayload{Tick: in.Tick, From: plan.Next},
			DedupKey: fmt.Sprintf("%s:%s:%d:%s", service.WeatherHistoryUserJobKind, userID, in.Tick.Unix(), plan.Next.Format(time.DateOnly)),
			Options:  storequeue.EnqueueOptions{Queue: service.WeatherHistoryQueue, Priority: weatherUserPriority, UniquePeriod: 48 * time.Hour},
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue weather history continuation: %w", err)
		}
	}
	p.Logger.InfoContext(ctx, "planned weather history", slog.Bool("daily", plan.Daily), slog.Int("buckets", len(plan.Buckets)), slog.Bool("more", !plan.Next.IsZero()))
	return nil
}

type fetchJob struct {
	userID   string
	priority int
	period   time.Duration
	dedup    string
	payload  weatherFetchPayload
}

func (p *WeatherHistoryUser) enqueueFetch(ctx context.Context, job fetchJob) error {
	_, err := p.Queue.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.WeatherHistoryFetchJobKind, UserID: job.userID, Payload: job.payload, DedupKey: job.dedup,
		Options: storequeue.EnqueueOptions{
			Queue: service.WeatherHistoryQueue, Priority: job.priority, MaxAttempts: weatherFetchAttempts,
			UniquePeriod: job.period, UniqueStates: weatherUniqueStates,
		},
	})
	if err != nil {
		return fmt.Errorf("failed to enqueue weather history fetch: %w", err)
	}
	return nil
}

type WeatherHistoryFetch struct {
	Svc    WeatherHistoryPlanner
	Logger *slog.Logger
}

func (p *WeatherHistoryFetch) Process(ctx context.Context, raw json.RawMessage) error {
	if !p.Svc.Enabled() {
		return nil
	}
	var in weatherFetchPayload
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("failed to decode weather fetch payload: %w", err)
	}
	res, err := p.Svc.Fetch(ctx, service.WeatherFetchInput{DailyDay: in.DailyDay, Daily: in.Daily, Window: service.WeatherWindow{From: in.From, Through: in.Through}})
	p.Logger.InfoContext(ctx, "weather history fetch",
		slog.Bool("daily", in.Daily), slog.Int("candidates", res.Candidates), slog.Int("filled", res.Filled), slog.Int("missing", res.Missing),
		slog.Bool("deferred", isWeatherDefer(err)), slog.Bool("failed", err != nil && !isWeatherDefer(err)))
	return weatherOutcome(err)
}

func isWeatherDefer(err error) bool {
	var deferErr *service.WeatherDeferError
	return errors.As(err, &deferErr)
}

func weatherOutcome(err error) error {
	var deferErr *service.WeatherDeferError
	if errors.As(err, &deferErr) {
		return river.JobSnooze(max(time.Until(deferErr.Until), time.Second))
	}
	return riverOutcome(err)
}
