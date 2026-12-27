package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type RepairStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewRepairStore(pool *pgxpool.Pool) *RepairStore {
	return &RepairStore{pool: pool, queries: db.New(pool)}
}

func (s *RepairStore) CreateRepair(ctx context.Context, in service.RepairWrite) (service.Repair, error) {
	params := db.CreateRepairParams{
		ItemID: in.ItemID, Kind: in.Kind, Description: in.Description, DoneBy: firstNonEmptyPtr(in.DoneBy),
		DroppedOn: pgDate(in.DroppedOn), DueOn: pgDate(in.DueOn), DoneOn: pgDate(in.DoneOn),
	}
	params.CostMinor, params.Currency = moneyParams(in.Cost)
	row, err := s.queries.CreateRepair(ctx, params)
	if err != nil {
		return service.Repair{}, fmt.Errorf("failed to create repair: %w", mapNotFound(err))
	}
	return toRepair(row), nil
}

func (s *RepairStore) GetRepair(ctx context.Context, id uuid.UUID) (service.Repair, error) {
	row, err := s.queries.GetRepair(ctx, id)
	if err != nil {
		return service.Repair{}, fmt.Errorf("failed to get repair: %w", mapNotFound(err))
	}
	repairs := []service.Repair{toRepair(row)}
	if err := s.attachPhotos(ctx, repairs); err != nil {
		return service.Repair{}, err
	}
	return repairs[0], nil
}

func (s *RepairStore) UpdateRepair(ctx context.Context, in service.RepairWrite) (service.Repair, error) {
	params := db.UpdateRepairParams{
		ID: in.ID, Kind: in.Kind, Description: in.Description, DoneBy: firstNonEmptyPtr(in.DoneBy),
		DroppedOn: pgDate(in.DroppedOn), DueOn: pgDate(in.DueOn), DoneOn: pgDate(in.DoneOn),
	}
	params.CostMinor, params.Currency = moneyParams(in.Cost)
	row, err := s.queries.UpdateRepair(ctx, params)
	if err != nil {
		return service.Repair{}, fmt.Errorf("failed to update repair: %w", mapNotFound(err))
	}
	repairs := []service.Repair{toRepair(row)}
	if err := s.attachPhotos(ctx, repairs); err != nil {
		return service.Repair{}, err
	}
	return repairs[0], nil
}

func (s *RepairStore) DeleteRepair(ctx context.Context, id uuid.UUID) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if _, err := q.LockRepair(ctx, id); err != nil {
			return mapNotFound(err)
		}
		photos, err := q.ListRepairPhotos(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		if _, err := q.DeleteRepair(ctx, id); err != nil {
			return mapNotFound(err)
		}
		for _, photo := range photos {
			if err := retireItemImage(ctx, q, photo.ImageUrl); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to delete repair: %w", err)
	}
	return nil
}

func (s *RepairStore) ListItemRepairs(ctx context.Context, itemID uuid.UUID) ([]service.Repair, error) {
	rows, err := s.queries.ListItemRepairs(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list item repairs: %w", err)
	}
	repairs := make([]service.Repair, 0, len(rows))
	for _, row := range rows {
		repairs = append(repairs, toRepair(row))
	}
	if err := s.attachPhotos(ctx, repairs); err != nil {
		return nil, err
	}
	return repairs, nil
}

func (s *RepairStore) ListRepairs(ctx context.Context, filter service.RepairFilter) ([]service.Repair, error) {
	rows, err := s.queries.ListRepairs(ctx, db.ListRepairsParams{Open: filter.Open, IncludeArchived: filter.IncludeArchived})
	if err != nil {
		return nil, fmt.Errorf("failed to list repairs: %w", err)
	}
	repairs := make([]service.Repair, 0, len(rows))
	for _, row := range rows {
		repair := toRepair(row.ItemRepair)
		repair.ItemName, repair.ItemImageURL, repair.ItemImageLuminance, repair.ItemArchived = row.ItemName, ptrToString(row.ItemImageUrl), row.ItemImageLuminance, row.ItemArchived
		repairs = append(repairs, repair)
	}
	if filter.WithoutPhotos {
		return repairs, nil
	}
	if err := s.attachPhotos(ctx, repairs); err != nil {
		return nil, err
	}
	return repairs, nil
}

func (s *RepairStore) RecordReplacementImage(ctx context.Context, key string) error {
	if err := s.queries.RecordUploadObject(ctx, db.RecordUploadObjectParams{Key: key, Role: "replacement"}); err != nil {
		return fmt.Errorf("failed to record repair image: %w", err)
	}
	return nil
}

func (s *RepairStore) AddRepairPhoto(ctx context.Context, in service.AddRepairPhotoParams) (service.RepairPhoto, error) {
	var row db.CreateRepairPhotoRow
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if _, err := q.LockRepair(ctx, in.RepairID); err != nil {
			return mapNotFound(err)
		}
		if err := adoptItemImage(ctx, q, in.UploadKey); err != nil {
			return err
		}
		var err error
		row, err = q.CreateRepairPhoto(ctx, db.CreateRepairPhotoParams{
			RepairID:  in.RepairID,
			Stage:     in.Stage,
			ImageUrl:  fmt.Sprintf("%s%s", imageProxyPrefix, in.UploadKey),
			MaxPhotos: int32(in.MaxPhotos), //nolint:gosec // bounded by service.MaxRepairPhotos
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return service.ErrRepairPhotoLimit
		}
		return err
	})
	if err != nil {
		return service.RepairPhoto{}, fmt.Errorf("failed to add repair photo: %w", err)
	}
	return service.RepairPhoto{ID: row.ID, Stage: row.Stage, ImageURL: row.ImageUrl}, nil
}

func (s *RepairStore) DeleteRepairPhoto(ctx context.Context, in service.DeleteRepairPhotoInput) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		url, err := q.DeleteRepairPhoto(ctx, db.DeleteRepairPhotoParams{ID: in.PhotoID, RepairID: in.RepairID})
		if err != nil {
			return mapNotFound(err)
		}
		return retireItemImage(ctx, q, url)
	})
	if err != nil {
		return fmt.Errorf("failed to delete repair photo: %w", err)
	}
	return nil
}

func (s *RepairStore) ListRepairConflicts(ctx context.Context, in service.RepairConflictsInput) ([]service.RepairConflictRow, error) {
	from, until := pgDate(in.From), pgDate(in.Until)
	calendar, err := s.queries.ListRepairCalendarConflicts(ctx, db.ListRepairCalendarConflictsParams{ItemID: in.ItemID, FromOn: from, UntilOn: until})
	if err != nil {
		return nil, fmt.Errorf("failed to list calendar conflicts: %w", err)
	}
	days, err := s.queries.ListRepairTripDayConflicts(ctx, db.ListRepairTripDayConflictsParams{ItemID: in.ItemID, FromOn: from, UntilOn: until})
	if err != nil {
		return nil, fmt.Errorf("failed to list trip day conflicts: %w", err)
	}
	bags, err := s.queries.ListRepairTripBagConflicts(ctx, db.ListRepairTripBagConflictsParams{ItemID: in.ItemID, FromOn: from, UntilOn: until})
	if err != nil {
		return nil, fmt.Errorf("failed to list trip bag conflicts: %w", err)
	}

	out := make([]service.RepairConflictRow, 0, len(calendar)+len(days)+len(bags))
	for _, row := range calendar {
		out = append(out, service.RepairConflictRow{Kind: service.RepairConflictCalendar, Date: toPtr(row.WornOn.Time), Name: row.OutfitName})
	}
	for _, row := range days {
		out = append(out, service.RepairConflictRow{Kind: service.RepairConflictTripDay, Date: toPtr(row.Day.Time), TripID: row.TripID, Name: row.Destination})
	}
	for _, row := range bags {
		out = append(out, service.RepairConflictRow{Kind: service.RepairConflictTripBag, TripID: row.TripID, Name: row.Destination, From: row.DepartOn.Time, To: row.ReturnOn.Time})
	}
	return out, nil
}

func (s *RepairStore) ListRepairCalendarConflicts(ctx context.Context, in service.RepairCalendarConflictsInput) ([]service.RepairCalendarConflictRow, error) {
	if len(in.ItemIDs) == 0 {
		return nil, nil
	}
	rows, err := s.queries.ListRepairCalendarConflictsForItems(ctx, db.ListRepairCalendarConflictsForItemsParams{ItemIds: in.ItemIDs, FromOn: pgDate(&in.From)})
	if err != nil {
		return nil, fmt.Errorf("failed to list calendar conflicts: %w", err)
	}
	out := make([]service.RepairCalendarConflictRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, service.RepairCalendarConflictRow{ItemID: row.ItemID, Date: row.WornOn.Time, Name: row.OutfitName})
	}
	return out, nil
}

func (s *RepairStore) ListRepairShops(ctx context.Context, limit int) ([]service.RepairShopRow, error) {
	rows, err := s.queries.ListRepairShops(ctx, int32(limit)) //nolint:gosec // a handful of shops
	if err != nil {
		return nil, fmt.Errorf("failed to list repair shops: %w", err)
	}
	out := make([]service.RepairShopRow, 0, len(rows))
	for _, row := range rows {
		days := make([]int, len(row.Turnarounds))
		for i, d := range row.Turnarounds {
			days[i] = int(d)
		}
		out = append(out, service.RepairShopRow{Name: row.Shop, Turnarounds: days})
	}
	return out, nil
}

func (s *RepairStore) attachPhotos(ctx context.Context, repairs []service.Repair) error {
	if len(repairs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(repairs))
	index := make(map[uuid.UUID]int, len(repairs))
	for i, r := range repairs {
		ids[i], index[r.ID] = r.ID, i
	}
	rows, err := s.queries.ListRepairPhotos(ctx, ids)
	if err != nil {
		return fmt.Errorf("failed to list repair photos: %w", err)
	}
	for _, row := range rows {
		i := index[row.RepairID]
		repairs[i].Photos = append(repairs[i].Photos, service.RepairPhoto{ID: row.ID, Stage: row.Stage, ImageURL: row.ImageUrl})
	}
	return nil
}

func toRepair(row db.ItemRepair) service.Repair {
	return service.Repair{
		ID: row.ID, ItemID: row.ItemID, Kind: row.Kind, Description: row.Description,
		Cost: toMoney(row.CostMinor, row.Currency), DoneBy: ptrToString(row.DoneBy),
		DroppedOn: datePtrFromPg(row.DroppedOn), DueOn: datePtrFromPg(row.DueOn), DoneOn: datePtrFromPg(row.DoneOn),
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
	}
}

func moneyParams(m *service.Money) (*int64, *string) {
	if m == nil {
		return nil, nil
	}
	return &m.Minor, &m.Currency
}

func pgDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *t, Valid: true}
}

func datePtrFromPg(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	return toPtr(d.Time)
}

func (s *RepairStore) SumRepairCostByMonth(ctx context.Context, in service.RepairSpendRange) ([]service.RepairMonthCost, error) {
	rows, err := s.queries.SumRepairCostByMonth(ctx, db.SumRepairCostByMonthParams{FromOn: pgDate(&in.From), UntilOn: pgDate(&in.Until)})
	if err != nil {
		return nil, fmt.Errorf("failed to sum repair costs by month: %w", err)
	}
	out := make([]service.RepairMonthCost, 0, len(rows))
	for _, row := range rows {
		out = append(out, service.RepairMonthCost{Month: int(row.Month), Cost: service.Money{Minor: row.TotalMinor, Currency: row.Currency}, Jobs: int(row.Jobs)})
	}
	return out, nil
}

func (s *RepairStore) SumRepairCostByShop(ctx context.Context, in service.RepairSpendRange) ([]service.RepairShopCost, error) {
	rows, err := s.queries.SumRepairCostByShop(ctx, db.SumRepairCostByShopParams{FromOn: pgDate(&in.From), UntilOn: pgDate(&in.Until)})
	if err != nil {
		return nil, fmt.Errorf("failed to sum repair costs by shop: %w", err)
	}
	out := make([]service.RepairShopCost, 0, len(rows))
	for _, row := range rows {
		out = append(out, service.RepairShopCost{Shop: row.Shop, Cost: service.Money{Minor: row.TotalMinor, Currency: row.Currency}, Jobs: int(row.Jobs)})
	}
	return out, nil
}

func (s *RepairStore) ListRepairCareRows(ctx context.Context) ([]service.RepairCareRow, error) {
	rows, err := s.queries.ListRepairCareRows(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list repair care rows: %w", err)
	}
	out := make([]service.RepairCareRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, service.RepairCareRow{ItemID: row.ItemID, Wears: int(row.Wears), LastRepairOn: datePtrFromPg(row.LastDoneOn)})
	}
	return out, nil
}
