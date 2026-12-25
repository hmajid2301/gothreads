package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *ItemTransactions) CreateClone(ctx context.Context, input service.CreateCloneInput) (service.Item, error) {
	params, err := service.ItemInsertParams(input.UserID, input.Item)
	if err != nil {
		return service.Item{}, err
	}

	var item db.Item
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if input.LinkSource {
			if _, err := q.SetItemGroup(ctx, db.SetItemGroupParams{
				ID:      input.SourceID,
				GroupID: uuid.NullUUID{UUID: input.GroupID, Valid: true},
			}); err != nil {
				return fmt.Errorf("failed to link source item group: %w", err)
			}
		}
		row, err := q.CreateItem(ctx, params)
		if err != nil {
			return err
		}
		item = row
		return nil
	})
	if err != nil {
		return service.Item{}, err
	}
	return service.ItemFromRow(item), nil
}

func (s *ItemTransactions) LinkCopy(ctx context.Context, input service.LinkCopyInput) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		group := uuid.NullUUID{UUID: input.GroupID, Valid: true}
		if input.LinkSource {
			if _, err := q.SetItemGroup(ctx, db.SetItemGroupParams{ID: input.GroupID, GroupID: group}); err != nil {
				return fmt.Errorf("failed to link source item group: %w", mapNotFound(err))
			}
		}
		if _, err := q.SetItemGroup(ctx, db.SetItemGroupParams{ID: input.ItemID, GroupID: group}); err != nil {
			return fmt.Errorf("failed to link copy item group: %w", mapNotFound(err))
		}
		return nil
	})
}
