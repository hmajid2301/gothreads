package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/store/db"
)

type OutfitItemAppender struct {
	queries *db.Queries
}

func NewOutfitItemAppender(queries *db.Queries) *OutfitItemAppender {
	return &OutfitItemAppender{queries: queries}
}

func (s *OutfitItemAppender) AddItemToOutfit(ctx context.Context, outfitID, itemID uuid.UUID) error {
	if err := s.queries.AppendItemToOutfit(ctx, db.AppendItemToOutfitParams{OutfitID: outfitID, ItemID: itemID}); err != nil {
		return fmt.Errorf("failed to append item to outfit: %w", err)
	}
	return nil
}
