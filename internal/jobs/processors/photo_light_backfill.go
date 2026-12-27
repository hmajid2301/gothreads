package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
)

const PhotoLightBackfillKind = "item.photo_light.backfill"

type PhotoLightService interface {
	Run(ctx context.Context) (int, error)
}

type PhotoLightBackfill struct {
	Svc    PhotoLightService
	Logger *slog.Logger
}

func (p *PhotoLightBackfill) Process(ctx context.Context, _ json.RawMessage) error {
	n, err := p.Svc.Run(ctx)
	if err != nil {
		return fmt.Errorf("failed to backfill photo lightness: %w", err)
	}
	if n > 0 {
		p.Logger.InfoContext(ctx, "measured photo lightness", slog.Int("photos", n))
	}
	return nil
}
