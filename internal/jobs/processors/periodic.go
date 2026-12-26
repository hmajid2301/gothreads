package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"

	storequeue "gothreads/internal/store/queue"
)

const (
	AchievementsSweepAllKind = "achievements_sweep_all"
	AchievementsSweepKind    = "achievements_sweep"
	TasteProfileRefreshKind  = "taste_profile_refresh"
)

type ActiveUserLister interface {
	ListActiveUserIDs(ctx context.Context) ([]uuid.UUID, error)
}

type UserJobEnqueuer interface {
	Enqueue(ctx context.Context, input storequeue.EnqueueInput) (storequeue.EnqueueResult, error)
}

type UserFanOut struct {
	Kind   string
	Users  ActiveUserLister
	Queue  UserJobEnqueuer
	Logger *slog.Logger
}

func (p *UserFanOut) Process(ctx context.Context, _ json.RawMessage) error {
	userIDs, err := p.Users.ListActiveUserIDs(ctx)
	if err != nil {
		return fmt.Errorf("failed to list active users for %q: %w", p.Kind, err)
	}

	for _, userID := range userIDs {
		_, err := p.Queue.Enqueue(ctx, storequeue.EnqueueInput{
			Kind:     p.Kind,
			UserID:   userID.String(),
			DedupKey: fmt.Sprintf("%s:%s", p.Kind, userID),
			Options:  storequeue.EnqueueOptions{UniquePeriod: 24 * time.Hour},
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue %q for user %s: %w", p.Kind, userID, err)
		}
	}

	p.Logger.InfoContext(ctx, "fanned out periodic job", slog.String("kind", p.Kind), slog.Int("users", len(userIDs)))
	return nil
}

type Noop struct {
	Kind   string
	Logger *slog.Logger
}

func (p *Noop) Process(ctx context.Context, _ json.RawMessage) error {
	p.Logger.DebugContext(ctx, "skipped placeholder job", slog.String("kind", p.Kind))
	return nil
}
