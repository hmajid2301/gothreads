package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type OutfitItemAppender struct {
	queries *db.Queries
}

func NewOutfitItemAppender(queries *db.Queries) *OutfitItemAppender {
	return &OutfitItemAppender{queries: queries}
}

func (s *OutfitItemAppender) OutfitExists(ctx context.Context, outfitID uuid.UUID) (bool, error) {
	exists, err := s.queries.OutfitExists(ctx, outfitID)
	if err != nil {
		return false, fmt.Errorf("failed to check outfit %s exists: %w", outfitID, err)
	}
	return exists, nil
}

func (s *OutfitItemAppender) AddItemToOutfit(ctx context.Context, outfitID, itemID uuid.UUID) error {
	var rows int64
	_, err := withWornDaysSynced(ctx, s.queries, wornDaysChange{outfitID: outfitID, itemIDs: []uuid.UUID{itemID}, apply: func() error {
		var err error
		rows, err = s.queries.AppendItemToOutfit(ctx, db.AppendItemToOutfitParams{OutfitID: outfitID, ItemID: itemID})
		return err
	}})
	if err != nil {
		return fmt.Errorf("failed to append item to outfit: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("failed to append item to outfit %s: %w", outfitID, service.ErrOutfitNotFound)
	}
	return nil
}
