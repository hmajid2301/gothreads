package store

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *ItemTransactions) CreateCopies(ctx context.Context, input service.CreateCopiesInput) ([]service.Item, error) {
	params := make([]db.CreateItemParams, len(input.Items))
	for i, in := range input.Items {
		p, err := service.ItemInsertParams(input.UserID, in)
		if err != nil {
			return nil, err
		}
		params[i] = p
	}

	var items []service.Item
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		items = items[:0]
		q := s.queries.WithTx(tx)
		group := input.GroupID
		if group != uuid.Nil {
			if err := q.LockItemGroup(ctx, group); err != nil {
				return fmt.Errorf("failed to lock item group: %w", err)
			}
			if input.LinkSource {
				if _, err := q.SetItemGroup(ctx, db.SetItemGroupParams{
					ID:      input.SourceID,
					GroupID: uuid.NullUUID{UUID: group, Valid: true},
				}); err != nil {
					return fmt.Errorf("failed to link source item group: %w", mapNotFound(err))
				}
			}
			active, err := q.CountActiveCopies(ctx, group)
			if err != nil {
				return fmt.Errorf("failed to count copies: %w", err)
			}
			if int(active)+len(params) > service.MaxCopies {
				return service.ErrTooManyCopies
			}
		}
		for _, p := range params {
			if group != uuid.Nil {
				p.GroupID = uuid.NullUUID{UUID: group, Valid: true}
			}
			row, err := q.CreateItem(ctx, p)
			if err != nil {
				return fmt.Errorf("failed to create copy: %w", err)
			}
			if group == uuid.Nil {
				group = row.ID
				if row, err = q.SetItemGroup(ctx, db.SetItemGroupParams{ID: row.ID, GroupID: uuid.NullUUID{UUID: group, Valid: true}}); err != nil {
					return fmt.Errorf("failed to start item group: %w", err)
				}
			}
			items = append(items, service.ItemFromRow(row))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (s *ItemTransactions) ArchiveCopies(ctx context.Context, input service.ArchiveCopiesInput) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := q.LockItemGroup(ctx, input.GroupID); err != nil {
			return fmt.Errorf("failed to lock item group: %w", err)
		}
		n, err := q.ArchiveCopies(ctx, db.ArchiveCopiesParams{GroupID: input.GroupID, Ids: input.ItemIDs, LeftOn: pgtype.Date{Time: input.LeftOn, Valid: true}})
		if err != nil {
			return fmt.Errorf("failed to archive copies: %w", err)
		}
		if int(n) != len(input.ItemIDs) {
			return service.ErrCopySelection
		}
		left, err := q.CountActiveCopies(ctx, input.GroupID)
		if err != nil {
			return fmt.Errorf("failed to count copies: %w", err)
		}
		if left < 1 {
			return service.ErrCopySelection
		}
		return nil
	})
}

func (s *ItemTransactions) GroupCopies(ctx context.Context, input service.GroupCopiesInput) (uuid.UUID, error) {
	var target uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		rows, err := q.ListGroupKeys(ctx, input.ItemIDs)
		if err != nil {
			return fmt.Errorf("failed to load items to group: %w", err)
		}
		if len(rows) != len(input.ItemIDs) {
			return service.ErrItemNotFound
		}
		keys := make([]uuid.UUID, 0, len(rows))
		for _, row := range rows {
			if row.Category != rows[0].Category {
				return service.ErrMixedCategories
			}
			if row.ID == input.ItemIDs[0] {
				target = row.GroupKey
			}
			if !slices.Contains(keys, row.GroupKey) {
				keys = append(keys, row.GroupKey)
			}
		}
		slices.SortFunc(keys, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
		for _, key := range keys {
			if err := q.LockItemGroup(ctx, key); err != nil {
				return fmt.Errorf("failed to lock item group: %w", err)
			}
		}
		merged, err := q.MergeItemGroups(ctx, db.MergeItemGroupsParams{Target: target, Keys: keys})
		if err != nil {
			return fmt.Errorf("failed to merge item groups: %w", err)
		}
		active := 0
		for _, row := range merged {
			if row.Category != rows[0].Category {
				return service.ErrMixedCategories
			}
			if !row.Archived {
				active++
			}
		}
		if active > service.MaxCopies {
			return service.ErrTooManyCopies
		}
		if input.Name != "" {
			if err := q.RenameItemGroup(ctx, db.RenameItemGroupParams{Name: input.Name, GroupID: target}); err != nil {
				return fmt.Errorf("failed to rename copies: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return target, nil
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
