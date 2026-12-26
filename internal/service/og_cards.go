package service

import (
	"context"
	"log/slog"

	"github.com/gofrs/uuid/v5"
)

type OGCardPurger interface {
	PurgeOwner(ctx context.Context, ownerID uuid.UUID) error
}

// A photo can sit on many outfits' cards, so the owner's whole og/ prefix goes; the next unfurl re-renders.
func purgeOGCards(ctx context.Context, logger *slog.Logger, purger OGCardPurger, ownerID uuid.UUID) {
	if purger == nil || ownerID.IsNil() {
		return
	}
	if err := purger.PurgeOwner(ctx, ownerID); err != nil {
		logger.WarnContext(ctx, "failed to purge og cards", slog.String("owner_id", ownerID.String()), slog.Any("error", err))
	}
}
