package components

import "context"

type visualSearchKey struct{}

func WithVisualSearch(ctx context.Context) context.Context {
	return context.WithValue(ctx, visualSearchKey{}, true)
}

func VisualSearchOn(ctx context.Context) bool {
	on, _ := ctx.Value(visualSearchKey{}).(bool)
	return on
}
