package components

import (
	"context"

	"gothreads/internal/clock"
	"gothreads/internal/service"
)

type visualSearchKey struct{}

func WithVisualSearch(ctx context.Context) context.Context {
	return context.WithValue(ctx, visualSearchKey{}, true)
}

func VisualSearchOn(ctx context.Context) bool {
	on, _ := ctx.Value(visualSearchKey{}).(bool)
	return on
}

func DuplicateWatchOn(ctx context.Context, item service.Item) bool {
	return VisualSearchOn(ctx) && !item.Archived && service.DuplicateCheckOpen(item, clock.Now(ctx))
}
