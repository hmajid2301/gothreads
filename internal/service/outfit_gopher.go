package service

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/store/db"
)

func (s *OutfitService) ListBuilderGopherItems(ctx context.Context, ids []uuid.UUID) ([]Item, error) {
	user := identity.GetFromContext(ctx)
	if !user.IsAuthenticated || user.UserID == uuid.Nil || len(ids) == 0 {
		return nil, nil
	}

	rows, err := s.queries.ListBuilderGopherItems(ctx, db.ListBuilderGopherItemsParams{UserID: user.UserID, ItemIds: ids})
	if err != nil {
		return nil, fmt.Errorf("failed to list items for builder gopher: %w", err)
	}
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, Item{
			ID: row.ID, UserID: user.UserID, Name: row.Name, Category: row.Category,
			Color: rowString(row.Color), ColorSwatch: rowString(row.ColorSwatch), Pattern: rowString(row.Pattern),
			OuterwearType: rowString(row.OuterwearType), AccessoryType: rowString(row.AccessoryType),
		})
	}
	return items, nil
}
