package service

import (
	"context"
	"log/slog"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
)

type AchievementsSweepEnqueuer interface {
	EnqueueAchievementsSweep(ctx context.Context, in EnqueueAchievementsSweepInput) error
}

type EnqueueAchievementsSweepInput struct {
	UserID   uuid.UUID
	Timezone string
}

// requestAchievementsSweep is best effort: the nightly sweep picks up anything missed here.
func requestAchievementsSweep(ctx context.Context, enq AchievementsSweepEnqueuer) {
	if enq == nil {
		return
	}
	user := identity.GetFromContext(ctx)
	if user.UserID == uuid.Nil {
		return
	}
	in := EnqueueAchievementsSweepInput{UserID: user.UserID, Timezone: clock.Location(ctx).String()}
	if err := enq.EnqueueAchievementsSweep(ctx, in); err != nil {
		slog.WarnContext(ctx, "failed to enqueue achievements sweep", slog.String("user_id", user.UserID.String()), slog.Any("error", err))
	}
}
