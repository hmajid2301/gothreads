package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
)

const IdempotencyKeyPruneKind = "idempotency_key_prune"

type IdempotencyPruneService interface {
	Prune(ctx context.Context) (int64, error)
}

type IdempotencyKeyPrune struct {
	Svc    IdempotencyPruneService
	Logger *slog.Logger
}

func (p *IdempotencyKeyPrune) Process(ctx context.Context, _ json.RawMessage) error {
	n, err := p.Svc.Prune(ctx)
	if err != nil {
		return fmt.Errorf("failed to prune idempotency keys: %w", err)
	}
	p.Logger.InfoContext(ctx, "pruned old idempotency keys", slog.Int64("pruned", n))
	return nil
}
