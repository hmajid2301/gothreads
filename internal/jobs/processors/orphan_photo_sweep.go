package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"gothreads/internal/service"
)

const OrphanPhotoSweepKind = "storage_orphan_photo_sweep"

type OrphanPhotoSweepService interface {
	Run(ctx context.Context) (service.OrphanSweepResult, error)
}

type OrphanPhotoSweep struct {
	Svc OrphanPhotoSweepService
}

func (p *OrphanPhotoSweep) Process(ctx context.Context, _ json.RawMessage) error {
	if _, err := p.Svc.Run(ctx); err != nil {
		return fmt.Errorf("failed to sweep orphan photos: %w", err)
	}
	return nil
}
