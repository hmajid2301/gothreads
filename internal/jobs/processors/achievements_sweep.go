package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type AchievementsSweeper interface {
	Sweep(ctx context.Context) (int, error)
}

type TimezoneLookup interface {
	LocationTimezone(ctx context.Context) (string, error)
}

type achievementsSweepPayload struct {
	Timezone string `json:"timezone,omitempty"`
}

type AchievementsSweep struct {
	Svc    AchievementsSweeper
	Zones  TimezoneLookup
	Logger *slog.Logger
}

func (p *AchievementsSweep) Process(ctx context.Context, raw json.RawMessage) error {
	var payload achievementsSweepPayload
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return fmt.Errorf("failed to decode achievements sweep payload: %w", err)
		}
	}
	saved, err := p.Zones.LocationTimezone(ctx)
	if err != nil {
		p.Logger.WarnContext(ctx, "failed to get location timezone for achievements sweep", slog.Any("error", err))
	}
	ctx = clock.WithLocation(ctx, clock.Resolve(saved, payload.Timezone))

	n, err := p.Svc.Sweep(ctx)
	if err != nil {
		return fmt.Errorf("failed to sweep achievements: %w", err)
	}
	p.Logger.InfoContext(ctx, "swept achievements", slog.Int("awarded", n))
	return nil
}

// AchievementsSweepEnqueuer schedules the sweep for the next minute boundary, so every trigger within a minute
// shares one job that runs after all of them. Its dedup key differs from the nightly fan-out so neither swallows the other.
type AchievementsSweepEnqueuer struct {
	Queue UserJobEnqueuer
	Now   func() time.Time
}

func (e *AchievementsSweepEnqueuer) EnqueueAchievementsSweep(ctx context.Context, in service.EnqueueAchievementsSweepInput) error {
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	_, err := e.Queue.Enqueue(ctx, storequeue.EnqueueInput{
		Kind:     AchievementsSweepKind,
		UserID:   in.UserID.String(),
		Payload:  achievementsSweepPayload{Timezone: in.Timezone},
		DedupKey: fmt.Sprintf("%s:debounce:%s", AchievementsSweepKind, in.UserID),
		Options:  storequeue.EnqueueOptions{UniquePeriod: time.Minute, ScheduledAt: now().UTC().Truncate(time.Minute).Add(time.Minute)},
	})
	if err != nil {
		return fmt.Errorf("failed to enqueue achievements sweep: %w", err)
	}
	return nil
}
