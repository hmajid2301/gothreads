package service

import (
	"context"
	"fmt"
	"slices"
)

const (
	DefaultRepairTurnaroundDays = 7
	MaxRepairShops              = 6
)

type RepairShopRow struct {
	Name        string
	Turnarounds []int
}

type RepairShop struct {
	Name           string
	TurnaroundDays int
}

func (s *RepairService) RepairShops(ctx context.Context) ([]RepairShop, error) {
	rows, err := s.store.ListRepairShops(ctx, MaxRepairShops)
	if err != nil {
		return nil, fmt.Errorf("failed to list repair shops: %w", err)
	}
	shops := make([]RepairShop, 0, len(rows))
	for _, row := range rows {
		days, ok := medianDays(row.Turnarounds)
		if !ok {
			days = DefaultRepairTurnaroundDays
		}
		shops = append(shops, RepairShop{Name: row.Name, TurnaroundDays: days})
	}
	return shops, nil
}

func medianDays(days []int) (int, bool) {
	if len(days) == 0 {
		return 0, false
	}
	sorted := slices.Sorted(slices.Values(days))
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid], true
	}
	return (sorted[mid-1] + sorted[mid] + 1) / 2, true
}
