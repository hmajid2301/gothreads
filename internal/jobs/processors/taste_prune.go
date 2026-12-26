package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
)

const TasteSignalPruneKind = "taste_signal_prune"

type TastePruneService interface {
	Prune(ctx context.Context) (int64, error)
}

type TasteSignalPrune struct {
	Svc    TastePruneService
	Logger *slog.Logger
}

func (p *TasteSignalPrune) Process(ctx context.Context, _ json.RawMessage) error {
	n, err := p.Svc.Prune(ctx)
	if err != nil {
		return fmt.Errorf("failed to prune taste signals: %w", err)
	}
	p.Logger.InfoContext(ctx, "pruned old taste signals", slog.Int64("pruned", n))
	return nil
}
