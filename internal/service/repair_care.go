package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	MaxCareItems = 3
	MinCareWears = 10
)

var careProneCategories = []string{"Shoes", "Outerwear"}

type RepairCareRow struct {
	ItemID       uuid.UUID
	Wears        int
	LastRepairOn *time.Time
}

type CareItem struct {
	Item         Item
	Wears        int
	LastRepairOn *time.Time
}

func (s *RepairService) MightNeedCare(ctx context.Context, items []Item) ([]CareItem, error) {
	rows, err := s.store.ListRepairCareRows(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list repair care rows: %w", err)
	}
	byID := make(map[uuid.UUID]Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	out := make([]CareItem, 0, MaxCareItems)
	for _, row := range rows {
		item, ok := byID[row.ItemID]
		if !ok || item.Archived || item.IsDraft || item.AtRepair || row.Wears < MinCareWears {
			continue
		}
		out = append(out, CareItem{Item: item, Wears: row.Wears, LastRepairOn: row.LastRepairOn})
	}
	slices.SortStableFunc(out, func(a, b CareItem) int {
		if pa, pb := careProne(a.Item), careProne(b.Item); pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.Wears, a.Wears), strings.Compare(strings.ToLower(a.Item.Name), strings.ToLower(b.Item.Name)))
	})
	if len(out) > MaxCareItems {
		out = out[:MaxCareItems]
	}
	return out, nil
}

func careProne(item Item) bool {
	return slices.Contains(careProneCategories, item.Category) || mainlyNeverWashMaterial(item.Materials)
}
