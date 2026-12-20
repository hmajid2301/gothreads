package store

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type WearStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewWearStore(pool *pgxpool.Pool) *WearStore {
	return &WearStore{pool: pool, queries: db.New(pool)}
}

func (s *WearStore) CreateWearEvent(ctx context.Context, input service.CreateWearEventInput) (service.WearEvent, error) {
	row, err := s.queries.CreateWearEvent(ctx, db.CreateWearEventParams{
		ItemID: input.ItemID,
		WornOn: pgtype.Date{Time: input.WornOn, Valid: true},
		Source: string(input.Source),
		Notes:  firstNonEmptyPtr(input.Notes),
	})
	if err != nil {
		return service.WearEvent{}, fmt.Errorf("failed to create wear event: %w", mapNotFound(err))
	}

	return service.WearEvent{
		ID:        row.ID,
		UserID:    row.UserID,
		ItemID:    row.ItemID,
		WornOn:    row.WornOn.Time,
		Source:    service.WearSource(row.Source),
		Notes:     ptrToString(row.Notes),
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
		WearCount: int(row.WearCount),
		Laundry: service.Laundry{
			WearsSinceWash: int(row.WearsSinceWash),
			Threshold:      int(row.LaundryThreshold),
		},
		Price: toMoney(row.PriceMinor, row.Currency),
	}, nil
}

func (s *WearStore) ListItemWearEvents(ctx context.Context, itemID uuid.UUID) ([]service.WearEvent, error) {
	rows, err := s.queries.ListItemWearEvents(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list item wear events: %w", err)
	}

	events := make([]service.WearEvent, len(rows))
	for i, r := range rows {
		events[i] = service.WearEvent{
			ID:         r.ID,
			UserID:     r.UserID,
			ItemID:     r.ItemID,
			WornOn:     r.WornOn.Time,
			Source:     service.WearSource(r.Source),
			OutfitName: ptrToString(r.OutfitName),
			Occasions:  r.Occasions,
			Notes:      ptrToString(r.Notes),
			CreatedAt:  timeFromTimestamptz(r.CreatedAt),
		}
	}
	return events, nil
}

func (s *WearStore) DeleteWearEvent(ctx context.Context, input service.DeleteWearEventInput) (service.WearTotals, error) {
	row, err := s.queries.DeleteWearEvent(ctx, db.DeleteWearEventParams{WearID: input.WearID, ItemID: input.ItemID})
	if err != nil {
		return service.WearTotals{}, fmt.Errorf("failed to delete wear event: %w", mapNotFound(err))
	}

	return service.WearTotals{
		WearCount: int(row.WearCount),
		Laundry: service.Laundry{
			WearsSinceWash: int(row.WearsSinceWash),
			Threshold:      int(row.LaundryThreshold),
		},
		Price: toMoney(row.PriceMinor, row.Currency),
	}, nil
}

func (s *WearStore) MarkItemWashed(ctx context.Context, itemID uuid.UUID) (service.Laundry, error) {
	row, err := s.queries.MarkItemWashed(ctx, itemID)
	if err != nil {
		return service.Laundry{}, fmt.Errorf("failed to mark item washed: %w", mapNotFound(err))
	}

	return service.Laundry{
		WearsSinceWash: int(row.WearsSinceWash),
		Threshold:      int(row.LaundryThreshold),
	}, nil
}

func (s *WearStore) ListLastWornDates(ctx context.Context) (map[uuid.UUID]time.Time, error) {
	rows, err := s.queries.ListLastWornDates(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list last worn dates: %w", err)
	}
	out := make(map[uuid.UUID]time.Time, len(rows))
	for _, r := range rows {
		out[r.ItemID] = r.LastWorn.Time
	}
	return out, nil
}

func (s *WearStore) ListOutfitDays(ctx context.Context, from, to time.Time) ([]service.OutfitDay, error) {
	rows, err := s.queries.ListOutfitDays(ctx, db.ListOutfitDaysParams{
		FromDay: pgtype.Date{Time: from, Valid: true},
		ToDay:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit days: %w", err)
	}

	itemRows, err := s.queries.ListOutfitDayItems(ctx, db.ListOutfitDayItemsParams{
		FromDay: pgtype.Date{Time: from, Valid: true},
		ToDay:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit day items: %w", err)
	}
	occasionRows, err := s.queries.ListOutfitDayOccasions(ctx, db.ListOutfitDayOccasionsParams{
		FromDay: pgtype.Date{Time: from, Valid: true},
		ToDay:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit day occasions: %w", err)
	}
	occasionsByDay := make(map[string][]service.Occasion)
	for _, r := range occasionRows {
		key := r.WornOn.Time.Format(time.DateOnly)
		occasionsByDay[key] = append(occasionsByDay[key], toOccasion(r.ID, r.Name, r.ArchivedAt))
	}

	itemsByDay := make(map[string][]service.Item)
	for _, r := range itemRows {
		key := r.WornOn.Time.Format(time.DateOnly)
		item := service.Item{ID: r.ID, Name: r.Name, Category: r.Category, ImageURL: ptrToString(r.ImageUrl)}
		itemsByDay[key] = append(itemsByDay[key], item)
	}

	days := make([]service.OutfitDay, len(rows))
	for i, r := range rows {
		days[i] = service.OutfitDay{
			Day:        r.WornOn.Time,
			OutfitID:   r.OutfitID,
			OutfitName: r.OutfitName,
			Status:     service.OutfitDayStatus(r.Status),
			Items:      itemsByDay[r.WornOn.Time.Format(time.DateOnly)],
			Cover:      ptrToString(r.PhotoUrl),
			Swapped:    r.Swapped,
			Occasions:  occasionsByDay[r.WornOn.Time.Format(time.DateOnly)],
		}
	}
	return days, nil
}

func (s *WearStore) SetOutfitDay(ctx context.Context, params service.SetOutfitDayParams) (service.OutfitDay, error) {
	date := pgtype.Date{Time: params.Day, Valid: true}
	var row db.SetOutfitDayRow
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, apply: func(q *db.Queries) error {
		var err error
		row, err = setCalendarOutfit(ctx, q, params)
		return err
	}})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to set outfit day: %w", mapNotFound(err))
	}
	od := service.OutfitDay{Day: row.WornOn.Time, OutfitID: row.OutfitID, OutfitName: row.OutfitName, Status: service.OutfitDayStatus(row.Status), Swapped: row.Swapped}
	return od, nil
}

func setCalendarOutfit(ctx context.Context, q *db.Queries, params service.SetOutfitDayParams) (db.SetOutfitDayRow, error) {
	date := pgtype.Date{Time: params.Day, Valid: true}
	row, err := q.SetOutfitDay(ctx, db.SetOutfitDayParams{WornOn: date, OutfitID: params.OutfitID, Status: string(params.Status)})
	if err != nil {
		return db.SetOutfitDayRow{}, err
	}
	if err := q.DropTripLooksOnCalendarDay(ctx, date); err != nil {
		return db.SetOutfitDayRow{}, fmt.Errorf("failed to drop superseded trip looks: %w", err)
	}
	if err := q.DropTripDayDraftsOnCalendarDay(ctx, date); err != nil {
		return db.SetOutfitDayRow{}, fmt.Errorf("failed to drop superseded trip drafts: %w", err)
	}
	return row, nil
}

func (s *WearStore) SetOutfitDayItems(ctx context.Context, day time.Time, itemIDs []uuid.UUID) (service.OutfitDay, error) {
	if itemIDs == nil {
		itemIDs = []uuid.UUID{}
	}
	date := pgtype.Date{Time: day, Valid: true}
	var row db.SetOutfitDayItemsRow
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, apply: func(q *db.Queries) error {
		var err error
		row, err = q.SetOutfitDayItems(ctx, db.SetOutfitDayItemsParams{WornOn: date, ItemIds: itemIDs})
		return err
	}})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to set outfit day items: %w", mapNotFound(err))
	}
	od := service.OutfitDay{Day: row.WornOn.Time, OutfitID: row.OutfitID, OutfitName: row.OutfitName, Status: service.OutfitDayStatus(row.Status), Swapped: row.Swapped}
	return od, nil
}

func (s *WearStore) ConfirmOutfitDay(ctx context.Context, day time.Time) (service.OutfitDay, error) {
	date := pgtype.Date{Time: day, Valid: true}
	var row db.ConfirmOutfitDayRow
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, apply: func(q *db.Queries) error {
		var err error
		row, err = q.ConfirmOutfitDay(ctx, date)
		return err
	}})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to confirm outfit day: %w", mapNotFound(err))
	}
	od := service.OutfitDay{Day: row.WornOn.Time, OutfitID: row.OutfitID, OutfitName: row.OutfitName, Status: service.OutfitDayStatus(row.Status), Swapped: row.Swapped}
	return od, nil
}

func (s *WearStore) ClearOutfitDay(ctx context.Context, day time.Time) error {
	date := pgtype.Date{Time: day, Valid: true}
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, apply: func(q *db.Queries) error {
		return q.ClearOutfitDay(ctx, date)
	}})
	if err != nil {
		return fmt.Errorf("failed to clear outfit day: %w", err)
	}
	return nil
}

func (s *WearStore) SetOutfitDayOccasions(ctx context.Context, day time.Time, occasionIDs []uuid.UUID) error {
	if occasionIDs == nil {
		occasionIDs = []uuid.UUID{}
	}
	date := pgtype.Date{Time: day, Valid: true}
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, apply: func(q *db.Queries) error {
		exists, err := q.OutfitDayExists(ctx, date)
		if err != nil {
			return err
		}
		if !exists {
			return service.ErrNotFound
		}
		if err := q.DeleteOutfitDayOccasions(ctx, date); err != nil {
			return err
		}
		return q.InsertOutfitDayOccasions(ctx, db.InsertOutfitDayOccasionsParams{WornOn: date, OccasionIds: occasionIDs})
	}})
	if err != nil {
		return fmt.Errorf("failed to set outfit day occasions: %w", err)
	}
	return nil
}

type calendarDayWrite struct {
	date  pgtype.Date
	apply func(*db.Queries) error
}

func (s *WearStore) writeCalendarDay(ctx context.Context, write calendarDayWrite) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := q.LockCalendarDay(ctx, write.date); err != nil {
			return fmt.Errorf("failed to lock calendar day: %w", err)
		}
		// Use a fresh snapshot after acquiring the lock.
		return write.apply(q)
	})
}

func (s *WearStore) SetOutfitDayPhoto(ctx context.Context, day time.Time, photoURL string) error {
	params := db.SetOutfitDayPhotoParams{PhotoUrl: photoURL, WornOn: pgtype.Date{Time: day, Valid: true}}
	if _, err := s.queries.SetOutfitDayPhoto(ctx, params); err != nil {
		return fmt.Errorf("failed to set outfit day photo: %w", mapNotFound(err))
	}
	return nil
}

func (s *WearStore) ClearOutfitDayPhoto(ctx context.Context, day time.Time) error {
	if err := s.queries.ClearOutfitDayPhoto(ctx, pgtype.Date{Time: day, Valid: true}); err != nil {
		return fmt.Errorf("failed to clear outfit day photo: %w", err)
	}
	return nil
}

func (s *WearStore) ListItemWearsSince(ctx context.Context, from time.Time) ([]service.ItemWear, error) {
	rows, err := s.queries.ListItemWearsSince(ctx, pgtype.Date{Time: from, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("failed to list item wears: %w", err)
	}
	out := make([]service.ItemWear, 0, len(rows))
	for _, r := range rows {
		out = append(out, service.ItemWear{ItemID: r.ItemID, WornOn: r.WornOn.Time})
	}
	return out, nil
}

func (s *WearStore) ListOutfitWearsSince(ctx context.Context, from time.Time) ([]service.OutfitWear, error) {
	rows, err := s.queries.ListOutfitWearsSince(ctx, pgtype.Date{Time: from, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit wears: %w", err)
	}
	var out []service.OutfitWear
	for _, r := range rows {
		out = append(out, service.OutfitWear{OutfitID: r.OutfitID, WornOn: r.WornOn.Time})
	}
	return out, nil
}
