package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

var errGroupMoved = errors.New("item group changed while waiting for its lock")

const groupLockAttempts = 5

func (s *ItemTransactions) CreateCopies(ctx context.Context, input service.CreateCopiesInput) ([]service.Item, error) {
	params := make([]db.CreateItemParams, len(input.Items))
	for i, in := range input.Items {
		p, err := service.ItemInsertParams(input.UserID, in)
		if err != nil {
			return nil, fmt.Errorf("failed to build copy params: %w", err)
		}
		params[i] = p
	}

	group := input.GroupID
	for range groupLockAttempts {
		items, moved, err := s.createCopies(ctx, input.SourceID, group, params)
		if errors.Is(err, errGroupMoved) {
			group = moved
			continue
		}
		return items, err
	}
	return nil, fmt.Errorf("failed to create copies: %w", errGroupMoved)
}

func (s *ItemTransactions) createCopies(ctx context.Context, sourceID, group uuid.UUID, params []db.CreateItemParams) ([]service.Item, uuid.UUID, error) {
	var items []service.Item
	var moved uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		items = items[:0]
		q := s.queries.WithTx(tx)
		if group != uuid.Nil {
			if err := q.LockItemGroup(ctx, group); err != nil {
				return fmt.Errorf("failed to lock item group: %w", err)
			}
			if sourceID != uuid.Nil {
				key, err := q.GetItemGroupKey(ctx, sourceID)
				if err != nil {
					return fmt.Errorf("failed to read source item group: %w", mapNotFound(err))
				}
				if key.GroupKey != group {
					moved = key.GroupKey
					return errGroupMoved
				}
				if key.Ungrouped {
					if _, err := q.SetItemGroup(ctx, db.SetItemGroupParams{ID: sourceID, GroupID: uuid.NullUUID{UUID: group, Valid: true}}); err != nil {
						return fmt.Errorf("failed to link source item group: %w", mapNotFound(err))
					}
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
		return nil, moved, err
	}
	return items, uuid.Nil, nil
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
	for range groupLockAttempts {
		target, err := s.groupCopies(ctx, input)
		if errors.Is(err, errGroupMoved) {
			continue
		}
		return target, err
	}
	return uuid.Nil, fmt.Errorf("failed to group copies: %w", errGroupMoved)
}

func (s *ItemTransactions) groupCopies(ctx context.Context, input service.GroupCopiesInput) (uuid.UUID, error) {
	var target uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		seen, err := q.ListGroupKeys(ctx, input.ItemIDs)
		if err != nil {
			return fmt.Errorf("failed to load items to group: %w", err)
		}
		keys := sortedGroupKeys(len(seen), func(i int) uuid.UUID { return seen[i].GroupKey })
		for _, key := range keys {
			if err := q.LockItemGroup(ctx, key); err != nil {
				return fmt.Errorf("failed to lock item group: %w", err)
			}
		}
		rows, err := q.LockGroupKeys(ctx, input.ItemIDs)
		if err != nil {
			return fmt.Errorf("failed to lock items to group: %w", err)
		}
		if len(rows) != len(input.ItemIDs) {
			return service.ErrItemNotFound
		}
		if !slices.Equal(keys, sortedGroupKeys(len(rows), func(i int) uuid.UUID { return rows[i].GroupKey })) {
			return errGroupMoved
		}
		for _, row := range rows {
			if row.Category != rows[0].Category {
				return service.ErrMixedCategories
			}
			if row.ID == input.ItemIDs[0] {
				target = row.GroupKey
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

func sortedGroupKeys(n int, key func(int) uuid.UUID) []uuid.UUID {
	keys := make([]uuid.UUID, 0, n)
	for i := range n {
		if k := key(i); !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return keys
}
