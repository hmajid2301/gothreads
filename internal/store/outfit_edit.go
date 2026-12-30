package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type OutfitEditStore struct {
	pool *pgxpool.Pool
}

func NewOutfitEditStore(pool *pgxpool.Pool) *OutfitEditStore {
	return &OutfitEditStore{pool: pool}
}

func (s *OutfitEditStore) EditOutfit(ctx context.Context, params db.UpdateOutfitParams) (db.UpdateOutfitRow, service.OutfitWornSync, error) {
	var row db.UpdateOutfitRow
	var synced service.OutfitWornSync
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := db.New(tx)
		var err error
		synced, err = withWornDaysSynced(ctx, q, wornDaysChange{outfitID: params.ID, itemIDs: params.ItemIds, apply: func() error {
			row, err = q.UpdateOutfit(ctx, params)
			return err
		}})
		return err
	})
	if err != nil {
		return db.UpdateOutfitRow{}, service.OutfitWornSync{}, fmt.Errorf("failed to edit outfit: %w", mapNotFound(err))
	}
	return row, synced, nil
}

func (s *OutfitEditStore) RestoreOutfitItems(ctx context.Context, in service.RestoreOutfitItemsInput) (service.OutfitWornSync, error) {
	var synced service.OutfitWornSync
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := db.New(tx)
		if len(in.ItemIDs) == 0 {
			return service.ErrNotFound
		}
		var err error
		synced, err = withWornDaysSynced(ctx, q, wornDaysChange{outfitID: in.OutfitID, itemIDs: in.ItemIDs, apply: func() error {
			_, err := q.SetOutfitItems(ctx, db.SetOutfitItemsParams{OutfitID: in.OutfitID, ItemIds: in.ItemIDs})
			return err
		}})
		return err
	})
	if err != nil {
		return service.OutfitWornSync{}, fmt.Errorf("failed to restore outfit items: %w", mapNotFound(err))
	}
	return synced, nil
}

type wornDaysChange struct {
	outfitID uuid.UUID
	itemIDs  []uuid.UUID
	apply    func() error
}

// Worn days lock in date order and their pieces lock in UUID order before any wear moves, matching the calendar's lock order.
func withWornDaysSynced(ctx context.Context, q *db.Queries, in wornDaysChange) (service.OutfitWornSync, error) {
	unique := slices.Compact(slices.SortedFunc(slices.Values(in.itemIDs), func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }))
	own, err := q.CountOwnItems(ctx, unique)
	if err != nil {
		return service.OutfitWornSync{}, fmt.Errorf("failed to check pieces: %w", err)
	}
	if int(own) != len(unique) {
		return service.OutfitWornSync{}, service.ErrNotFound
	}
	before, err := q.ListOutfitItemIDs(ctx, in.outfitID)
	if err != nil {
		return service.OutfitWornSync{}, fmt.Errorf("failed to list outfit items: %w", err)
	}
	entries, err := q.ListOutfitWornEntries(ctx, in.outfitID)
	if err != nil {
		return service.OutfitWornSync{}, fmt.Errorf("failed to list worn days: %w", err)
	}
	for i, e := range entries {
		if i > 0 && e.WornOn.Time.Equal(entries[i-1].WornOn.Time) {
			continue
		}
		if err := q.LockCalendarDay(ctx, e.WornOn); err != nil {
			return service.OutfitWornSync{}, fmt.Errorf("failed to lock calendar day: %w", err)
		}
	}
	logged, err := q.ListOutfitWornEntryItemIDs(ctx, in.outfitID)
	if err != nil {
		return service.OutfitWornSync{}, fmt.Errorf("failed to list logged pieces: %w", err)
	}
	if err := q.LockItemsForWears(ctx, slices.Concat(before, logged, in.itemIDs)); err != nil {
		return service.OutfitWornSync{}, fmt.Errorf("failed to lock pieces: %w", err)
	}
	if err := in.apply(); err != nil {
		return service.OutfitWornSync{}, err
	}
	after, err := q.ListOutfitItemIDs(ctx, in.outfitID)
	if err != nil {
		return service.OutfitWornSync{}, fmt.Errorf("failed to list outfit items: %w", err)
	}
	synced := service.OutfitWornSync{PreviousItemIDs: before}
	if sameIDSet(before, after) {
		return synced, nil
	}
	if entries, err = q.ListOutfitWornEntries(ctx, in.outfitID); err != nil {
		return service.OutfitWornSync{}, fmt.Errorf("failed to list worn days: %w", err)
	}
	for _, e := range entries {
		if _, err := q.RepointCalendarEntry(ctx, db.RepointCalendarEntryParams{EntryID: e.ID, OutfitID: in.outfitID}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return service.OutfitWornSync{}, fmt.Errorf("failed to sync worn day wears: %w", err)
		}
		synced.Days = append(synced.Days, e.WornOn.Time)
	}
	return synced, nil
}
