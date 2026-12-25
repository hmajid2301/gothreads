package visual

import (
	"context"
	"log/slog"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

const sweepBatch = 200

type Sweeper struct {
	store    SweepStore
	enqueuer service.ItemEmbedEnqueuer
	logger   *slog.Logger
	key      ModelKey
}

type NewSweeperInput struct {
	Store    SweepStore
	Enqueuer service.ItemEmbedEnqueuer
	Logger   *slog.Logger
	Key      ModelKey
}

func NewSweeper(in NewSweeperInput) *Sweeper {
	return &Sweeper{store: in.Store, enqueuer: in.Enqueuer, logger: in.Logger, key: in.Key}
}

func (s *Sweeper) RunOnce(ctx context.Context) error {
	if n, err := s.store.DeleteOrphanItemEmbeddings(ctx); err != nil {
		s.logger.ErrorContext(ctx, "failed to delete orphan item embeddings", slog.Any("error", err))
	} else if n > 0 {
		s.logger.InfoContext(ctx, "deleted orphan item embeddings", slog.Int64("count", n))
	}
	if _, err := s.store.PruneItemEmbedJobs(ctx); err != nil {
		s.logger.ErrorContext(ctx, "failed to prune item embed jobs", slog.Any("error", err))
	}

	candidates, err := s.store.ListItemsNeedingEmbedding(ctx, ListNeedingEmbeddingInput{Key: s.key, Limit: sweepBatch})
	if err != nil {
		s.logger.ErrorContext(ctx, "failed to list items needing embedding", slog.Any("error", err))
		return err
	}
	var firstErr error
	for _, c := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		userCtx := identity.SetInContext(ctx, identity.User{UserID: c.UserID, IsAuthenticated: true})
		if err := s.enqueuer.EnqueueItemEmbed(userCtx, service.EnqueueItemEmbedInput{UserID: c.UserID, ItemID: c.ItemID, Backfill: true}); err != nil {
			s.logger.WarnContext(ctx, "failed to enqueue item embedding", slog.String("item_id", c.ItemID.String()), slog.Any("error", err))
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if len(candidates) > 0 {
		s.logger.InfoContext(ctx, "queued item embeddings", slog.Int("count", len(candidates)))
	}
	return firstErr
}
