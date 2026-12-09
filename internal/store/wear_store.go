package store

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type WearStore struct {
	queries *db.Queries
}

func NewWearStore(queries *db.Queries) *WearStore {
	return &WearStore{queries: queries}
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
			ID:        r.ID,
			UserID:    r.UserID,
			ItemID:    r.ItemID,
			WornOn:    r.WornOn.Time,
			Source:    service.WearSource(r.Source),
			Notes:     ptrToString(r.Notes),
			CreatedAt: timeFromTimestamptz(r.CreatedAt),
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

func (s *WearStore) ListOutfitDays(ctx context.Context, from, to time.Time) ([]service.OutfitDay, error) {
	rows, err := s.queries.ListOutfitDays(ctx, db.ListOutfitDaysParams{
		FromDay: pgtype.Date{Time: from, Valid: true},
		ToDay:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit days: %w", err)
	}
	days := make([]service.OutfitDay, len(rows))
	for i, r := range rows {
		days[i] = service.OutfitDay{Day: r.WornOn.Time, OutfitID: r.OutfitID, OutfitName: r.OutfitName, Status: service.OutfitDayStatus(r.Status)}
	}
	return days, nil
}

func (s *WearStore) SetOutfitDay(ctx context.Context, params service.SetOutfitDayParams) (service.OutfitDay, error) {
	row, err := s.queries.SetOutfitDay(ctx, db.SetOutfitDayParams{
		WornOn:   pgtype.Date{Time: params.Day, Valid: true},
		OutfitID: params.OutfitID,
		Status:   string(params.Status),
	})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to set outfit day: %w", mapNotFound(err))
	}
	return service.OutfitDay{Day: row.WornOn.Time, OutfitID: row.OutfitID, OutfitName: row.OutfitName, Status: service.OutfitDayStatus(row.Status)}, nil
}

func (s *WearStore) ConfirmOutfitDay(ctx context.Context, day time.Time) (service.OutfitDay, error) {
	row, err := s.queries.ConfirmOutfitDay(ctx, pgtype.Date{Time: day, Valid: true})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to confirm outfit day: %w", mapNotFound(err))
	}
	return service.OutfitDay{Day: row.WornOn.Time, OutfitID: row.OutfitID, OutfitName: row.OutfitName, Status: service.OutfitDayStatus(row.Status)}, nil
}

func (s *WearStore) ClearOutfitDay(ctx context.Context, day time.Time) error {
	if err := s.queries.ClearOutfitDay(ctx, pgtype.Date{Time: day, Valid: true}); err != nil {
		return fmt.Errorf("failed to clear outfit day: %w", err)
	}
	return nil
}
