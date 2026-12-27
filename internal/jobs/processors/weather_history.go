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
	weatherFetchPeriod    = 24 * time.Hour
	weatherPlanPeriod     = 48 * time.Hour
)

const WeatherPlanAttempts = 5

var WeatherFetchRetries = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

var weatherUniqueStates = []rivertype.JobState{
	rivertype.JobStateAvailable, rivertype.JobStateCancelled, rivertype.JobStateCompleted, rivertype.JobStateDiscarded,
	rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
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
	DailyDay time.Time             `json:"daily_day"`
	Daily    bool                  `json:"daily,omitempty"`
	From     time.Time             `json:"from"`
	Through  time.Time             `json:"through"`
	Source   service.WeatherSource `json:"source"`
	Selector string                `json:"selector"`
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
			Options:  weatherPlanOptions(),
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
			Options:  weatherPlanOptions(),
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue weather sweep page: %w", err)
		}
	}
	p.Logger.InfoContext(ctx, "weather history sweep page", slog.Int("users", len(users)))
	return nil
}

func weatherPlanOptions() storequeue.EnqueueOptions {
	return storequeue.EnqueueOptions{
		Queue: service.WeatherHistoryQueue, Priority: weatherUserPriority, MaxAttempts: WeatherPlanAttempts, UniquePeriod: weatherPlanPeriod,
	}
}

type WeatherHistoryUser struct {
	Svc    WeatherHistoryPlanner
	Queue  UserJobEnqueuer
	Logger *slog.Logger
	Now    func() time.Time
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
		return weatherOutcome(err, p.Now)
	}
	if plan.Skipped {
		return nil
	}
	userID := identity.GetFromContext(ctx).UserID.String()
	for _, g := range plan.Groups {
		if err := p.enqueueFetch(ctx, userID, plan.DailyDay, g); err != nil {
			return err
		}
	}
	if !plan.Next.IsZero() {
		_, err := p.Queue.Enqueue(ctx, storequeue.EnqueueInput{
			Kind: service.WeatherHistoryUserJobKind, UserID: userID, Payload: weatherUserPayload{Tick: in.Tick, From: plan.Next},
			DedupKey: fmt.Sprintf("%s:%s:%d:%s", service.WeatherHistoryUserJobKind, userID, in.Tick.Unix(), plan.Next.Format(time.DateOnly)),
			Options:  weatherPlanOptions(),
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue weather history continuation: %w", err)
		}
	}
	p.Logger.InfoContext(ctx, "planned weather history", slog.Int("fetches", len(plan.Groups)), slog.Bool("more", !plan.Next.IsZero()))
	return nil
}

func (p *WeatherHistoryUser) enqueueFetch(ctx context.Context, userID string, dailyDay time.Time, g service.WeatherGroup) error {
	priority := weatherBucketPriority
	dedup := fmt.Sprintf("%s:%s:%s:%s:%s:%s", service.WeatherHistoryFetchJobKind, userID, g.Source,
		g.BucketStart.Format(time.DateOnly), service.WeatherBucketEnd(g.BucketStart).Format(time.DateOnly), g.Selector)
	if g.Daily {
		priority = weatherDailyPriority
		dedup = fmt.Sprintf("%s:%s:daily:%s:%s:%s", service.WeatherHistoryFetchJobKind, userID, dailyDay.Format(time.DateOnly), g.Source, g.Selector)
	}
	_, err := p.Queue.Enqueue(ctx, storequeue.EnqueueInput{
		Kind: service.WeatherHistoryFetchJobKind, UserID: userID, DedupKey: dedup,
		Payload: weatherFetchPayload{DailyDay: dailyDay, Daily: g.Daily, From: g.From, Through: g.Through, Source: g.Source, Selector: g.Selector},
		Options: storequeue.EnqueueOptions{
			Queue: service.WeatherHistoryQueue, Priority: priority, MaxAttempts: weatherFetchAttempts,
			UniquePeriod: weatherFetchPeriod, UniqueStates: weatherUniqueStates,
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
	Now    func() time.Time
}

func (p *WeatherHistoryFetch) Process(ctx context.Context, raw json.RawMessage) error {
	if !p.Svc.Enabled() {
		return nil
	}
	var in weatherFetchPayload
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("failed to decode weather fetch payload: %w", err)
	}
	res, err := p.Svc.Fetch(ctx, service.WeatherFetchInput{
		DailyDay: in.DailyDay, Daily: in.Daily, Window: service.WeatherWindow{From: in.From, Through: in.Through},
		Source: in.Source, Selector: in.Selector,
	})
	p.Logger.InfoContext(ctx, "weather history fetch",
		slog.Bool("daily", in.Daily), slog.String("source", string(in.Source)), slog.Bool("requested", res.Requested),
		slog.Int("candidates", res.Candidates), slog.Int("filled", res.Filled), slog.Int("missing", res.Missing),
		slog.Int("already_recorded", res.AlreadyRecorded),
		slog.Bool("deferred", isWeatherDefer(err)), slog.Bool("failed", err != nil && !isWeatherDefer(err)))
	return weatherOutcome(err, p.Now)
}

func isWeatherDefer(err error) bool {
	var deferErr *service.WeatherDeferError
	return errors.As(err, &deferErr)
}

func weatherOutcome(err error, now func() time.Time) error {
	var deferErr *service.WeatherDeferError
	if errors.As(err, &deferErr) {
		if now == nil {
			now = time.Now
		}
		return river.JobSnooze(max(deferErr.Until.Sub(now()), time.Second))
	}
	return riverOutcome(err)
}
