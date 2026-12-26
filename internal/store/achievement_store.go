package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service/achievements"
	"gothreads/internal/store/db"
)

type AchievementStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewAchievementStore(pool *pgxpool.Pool) *AchievementStore {
	return &AchievementStore{pool: pool, queries: db.New(pool)}
}

func (s *AchievementStore) LoadSnapshot(ctx context.Context) (achievements.Snapshot, error) {
	var snap achievements.Snapshot
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := db.New(tx)
		var err error
		if snap.Items, err = snapshotItems(ctx, q); err != nil {
			return err
		}
		if snap.Wears, err = snapshotWears(ctx, q); err != nil {
			return err
		}
		if snap.Repairs, err = snapshotRepairs(ctx, q); err != nil {
			return err
		}
		if snap.Trips, err = snapshotTrips(ctx, q); err != nil {
			return err
		}
		if snap.Entries, err = snapshotEntries(ctx, q); err != nil {
			return err
		}
		snap.WeeksLogged, err = snapshotEarnedOn(ctx, q, achievements.KindWeekLogged)
		return err
	})
	if err != nil {
		return achievements.Snapshot{}, fmt.Errorf("failed to load achievements snapshot: %w", err)
	}
	return snap, nil
}

func snapshotItems(ctx context.Context, q *db.Queries) (map[uuid.UUID]achievements.Item, error) {
	rows, err := q.ListAchievementItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list items: %w", err)
	}
	out := make(map[uuid.UUID]achievements.Item, len(rows))
	for _, r := range rows {
		var archivedAt *time.Time
		if r.ArchivedAt.Valid {
			archivedAt = &r.ArchivedAt.Time
		}
		var leftOn *time.Time
		if r.LeftOn.Valid {
			leftOn = &r.LeftOn.Time
		}
		out[r.ID] = achievements.Item{
			ID: r.ID, Name: r.Name, Category: r.Category, WearCount: int(r.WearCount), PriceMinor: ptrToInt64(r.PriceMinor),
			Currency: ptrToString(r.Currency), ColorSwatch: ptrToString(r.ColorSwatch), ArchivedAt: archivedAt, LeftOn: leftOn,
			ArchiveDestination: ptrToString(r.ArchiveDestination), ArchiveAmountMinor: r.ArchiveAmountMinor, ArchiveCurrency: ptrToString(r.ArchiveCurrency),
		}
	}
	return out, nil
}

func snapshotEarnedOn(ctx context.Context, q *db.Queries, kind achievements.Kind) ([]time.Time, error) {
	rows, err := q.ListAchievementEarnedOn(ctx, string(kind))
	if err != nil {
		return nil, fmt.Errorf("failed to list %s achievements: %w", kind, err)
	}
	out := make([]time.Time, len(rows))
	for i, r := range rows {
		out[i] = r.Time
	}
	return out, nil
}

func snapshotWears(ctx context.Context, q *db.Queries) ([]achievements.Wear, error) {
	rows, err := q.ListAchievementWears(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list wears: %w", err)
	}
	out := make([]achievements.Wear, len(rows))
	for i, r := range rows {
		out[i] = achievements.Wear{ItemID: r.ItemID, WornOn: r.WornOn.Time}
	}
	return out, nil
}

func snapshotRepairs(ctx context.Context, q *db.Queries) ([]achievements.Repair, error) {
	rows, err := q.ListAchievementRepairs(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list repairs: %w", err)
	}
	out := make([]achievements.Repair, len(rows))
	for i, r := range rows {
		out[i] = achievements.Repair{ID: r.ID, ItemID: r.ItemID, Kind: r.Kind, DoneOn: r.DoneOn.Time}
	}
	return out, nil
}

func snapshotTrips(ctx context.Context, q *db.Queries) ([]achievements.Trip, error) {
	rows, err := q.ListAchievementTrips(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list trips: %w", err)
	}
	out := make([]achievements.Trip, len(rows))
	for i, r := range rows {
		out[i] = achievements.Trip{
			ID: r.ID, Destination: r.Destination, DepartOn: r.DepartOn.Time, ReturnOn: r.ReturnOn.Time, Packed: int(r.Packed), Worn: int(r.Worn),
		}
	}
	return out, nil
}

func snapshotEntries(ctx context.Context, q *db.Queries) ([]achievements.WornEntry, error) {
	rows, err := q.ListAchievementWornEntries(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list worn entries: %w", err)
	}
	out := make([]achievements.WornEntry, len(rows))
	for i, r := range rows {
		out[i] = achievements.WornEntry{ID: r.ID, OutfitID: r.OutfitID, WornOn: r.WornOn.Time, PhotoURL: r.PhotoUrl, ItemIDs: r.ItemIds}
	}
	return out, nil
}

type awardRow struct {
	Kind     achievements.Kind `json:"kind"`
	RefKey   string            `json:"ref_key"`
	ItemID   uuid.NullUUID     `json:"item_id"`
	OutfitID uuid.NullUUID     `json:"outfit_id"`
	TripID   uuid.NullUUID     `json:"trip_id"`
	Payload  map[string]any    `json:"payload"`
	EarnedOn string            `json:"earned_on"`
}

func (s *AchievementStore) Record(ctx context.Context, in achievements.RecordInput) (int, error) {
	rows := make([]awardRow, len(in.Awards))
	for i, a := range in.Awards {
		payload := a.Payload
		if payload == nil {
			payload = map[string]any{}
		}
		rows[i] = awardRow{
			Kind: a.Kind, RefKey: a.RefKey, ItemID: optionalUUID(a.ItemID), OutfitID: optionalUUID(a.OutfitID), TripID: optionalUUID(a.TripID),
			Payload: payload, EarnedOn: a.EarnedOn.Format(time.DateOnly),
		}
	}
	awards, err := json.Marshal(rows)
	if err != nil {
		return 0, fmt.Errorf("failed to encode awards: %w", err)
	}
	kinds := make([]string, len(in.Kinds))
	for i, k := range in.Kinds {
		kinds[i] = string(k)
	}

	var inserted int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.LockAchievements(ctx); err != nil {
			return fmt.Errorf("failed to lock achievements: %w", err)
		}
		if inserted, err = q.InsertAchievements(ctx, db.InsertAchievementsParams{SeenBefore: pgtype.Date{Time: in.SeenBefore, Valid: true}, Awards: awards}); err != nil {
			return fmt.Errorf("failed to insert achievements: %w", err)
		}
		if err := q.MarkAchievementKindsBackfilled(ctx, kinds); err != nil {
			return fmt.Errorf("failed to mark achievement kinds backfilled: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("failed to record achievements: %w", err)
	}
	return int(inserted), nil
}

func (s *AchievementStore) List(ctx context.Context, in achievements.ListInput) ([]achievements.Achievement, error) {
	var kind *string
	if in.Kind != "" {
		kind = toPtr(string(in.Kind))
	}
	rows, err := s.queries.ListAchievements(ctx, db.ListAchievementsParams{Since: pgtype.Date{Time: in.Since, Valid: true}, Kind: kind})
	if err != nil {
		return nil, fmt.Errorf("failed to list achievements: %w", err)
	}
	return toAchievements(rows)
}

func (s *AchievementStore) ListUnseen(ctx context.Context, kinds []achievements.Kind) ([]achievements.Achievement, error) {
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = string(k)
	}
	rows, err := s.queries.ListUnseenAchievements(ctx, names)
	if err != nil {
		return nil, fmt.Errorf("failed to list unseen achievements: %w", err)
	}
	return toAchievements(rows)
}

func (s *AchievementStore) MarkSeen(ctx context.Context, ids []uuid.UUID) (int, error) {
	n, err := s.queries.MarkAchievementsSeen(ctx, ids)
	if err != nil {
		return 0, fmt.Errorf("failed to mark achievements seen: %w", err)
	}
	return int(n), nil
}

func (s *AchievementStore) CountByKind(ctx context.Context) (map[achievements.Kind]int, error) {
	rows, err := s.queries.CountAchievementsByKind(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to count achievements: %w", err)
	}
	out := make(map[achievements.Kind]int, len(rows))
	for _, r := range rows {
		out[achievements.Kind(r.Kind)] = int(r.Earned)
	}
	return out, nil
}

func toAchievements(rows []db.Achievement) ([]achievements.Achievement, error) {
	out := make([]achievements.Achievement, len(rows))
	for i, r := range rows {
		a := achievements.Achievement{
			ID: r.ID, Kind: achievements.Kind(r.Kind), RefKey: r.RefKey, ItemID: r.ItemID.UUID, OutfitID: r.OutfitID.UUID, TripID: r.TripID.UUID,
			EarnedOn: r.EarnedOn.Time, CreatedAt: r.CreatedAt.Time,
		}
		if r.SeenAt.Valid {
			a.SeenAt = &r.SeenAt.Time
		}
		if err := json.Unmarshal(r.Payload, &a.Payload); err != nil {
			return nil, fmt.Errorf("failed to decode achievement %s payload: %w", r.ID, err)
		}
		out[i] = a
	}
	return out, nil
}

func optionalUUID(id uuid.UUID) uuid.NullUUID {
	return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil}
}
