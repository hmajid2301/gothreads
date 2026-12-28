package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"gothreads/internal/service"
)

const PhotoColourBackfillKind = "item.photo_colour.backfill"

type PhotoColourBackfill struct {
	Svc    *service.PhotoColourBackfill
	Logger *slog.Logger
}

func (p *PhotoColourBackfill) Process(ctx context.Context, _ json.RawMessage) error {
	n, err := p.Svc.Run(ctx)
	if err != nil {
		return fmt.Errorf("failed to backfill cover photo colours: %w", err)
	}
	if n > 0 {
		p.Logger.InfoContext(ctx, "filled item swatches from cover photos", slog.Int("items", n))
	}
	return nil
}
