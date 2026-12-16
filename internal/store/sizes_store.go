package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type SizesStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewSizesStore(pool *pgxpool.Pool) *SizesStore {
	return &SizesStore{pool: pool, queries: db.New(pool)}
}

func (s *SizesStore) ListMeasurements(ctx context.Context) ([]service.Measurement, error) {
	rows, err := s.queries.ListBodyMeasurements(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list measurements: %w", err)
	}
	out := make([]service.Measurement, len(rows))
	for i, r := range rows {
		out[i] = service.Measurement{Kind: service.MeasurementKind(r.Kind), Value: int(r.Value), UpdatedAt: timeFromTimestamptz(r.UpdatedAt)}
	}
	return out, nil
}

func (s *SizesStore) SetMeasurements(ctx context.Context, userID uuid.UUID, values map[service.MeasurementKind]int) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		for kind, value := range values {
			if value > 0 {
				if err := q.UpsertBodyMeasurement(ctx, db.UpsertBodyMeasurementParams{UserID: userID, Kind: string(kind), Value: int32(value)}); err != nil {
					return fmt.Errorf("failed to save %s: %w", kind, err)
				}
				continue
			}
			if err := q.DeleteBodyMeasurement(ctx, string(kind)); err != nil {
				return fmt.Errorf("failed to delete %s: %w", kind, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to set measurements: %w", err)
	}
	return nil
}

func (s *SizesStore) ListMySizes(ctx context.Context) ([]service.MySize, error) {
	rows, err := s.queries.ListMySizes(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list my sizes: %w", err)
	}
	out := make([]service.MySize, len(rows))
	for i, r := range rows {
		out[i] = toMySize(r.ID, r.Category, r.Brand, r.SizeSystem, r.SizeValue)
	}
	return out, nil
}

func (s *SizesStore) UpsertMySize(ctx context.Context, userID uuid.UUID, m service.MySize) (service.MySize, error) {
	r, err := s.queries.UpsertMySize(ctx, db.UpsertMySizeParams{
		UserID:     userID,
		Category:   m.Category,
		SizeSystem: string(m.Size.System),
		SizeValue:  m.Size.Value,
		Brand:      m.Brand,
	})
	if err != nil {
		return service.MySize{}, fmt.Errorf("failed to upsert my size: %w", err)
	}
	return toMySize(r.ID, r.Category, r.Brand, r.SizeSystem, r.SizeValue), nil
}

func (s *SizesStore) DeleteMySize(ctx context.Context, id uuid.UUID) error {
	n, err := s.queries.DeleteMySize(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to delete my size: %w", err)
	}
	if n == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *SizesStore) ListOwnedSizes(ctx context.Context) ([]service.OwnedSize, error) {
	rows, err := s.queries.ListOwnedSizes(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list owned sizes: %w", err)
	}
	out := make([]service.OwnedSize, len(rows))
	for i, r := range rows {
		out[i] = service.OwnedSize{
			Category:  r.Category,
			Brand:     r.Brand,
			Size:      service.Size{System: service.SizeSystem(r.SizeSystem), Value: r.SizeValue},
			Count:     int(r.Count),
			RunsSmall: int(r.RunsSmall),
			RunsLarge: int(r.RunsLarge),
		}
	}
	return out, nil
}

func toMySize(id uuid.UUID, category, brand, system, value string) service.MySize {
	return service.MySize{ID: id, Category: category, Brand: brand, Size: service.Size{System: service.SizeSystem(system), Value: value}}
}
