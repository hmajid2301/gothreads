package service

import (
	"cmp"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"
)

const MaxRepairPickerOptions = 8

type RepairPickerInput struct {
	Items []Item
	Open  []Repair
	Query string
	Limit int
}

type RepairPickerOption struct {
	Item Item
	Away bool
	Shop string
}

// Without a query the most worn items come first: they are the likeliest to need care.
func RepairPickerOptions(in RepairPickerInput) []RepairPickerOption {
	shops := make(map[uuid.UUID]string, len(in.Open))
	away := make(map[uuid.UUID]bool, len(in.Open))
	for _, r := range in.Open {
		if !away[r.ItemID] {
			away[r.ItemID], shops[r.ItemID] = true, r.DoneBy
		}
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	items := make([]Item, 0, len(in.Items))
	for _, item := range in.Items {
		if item.Archived {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.Name), query) && !strings.Contains(strings.ToLower(item.Brand), query) {
			continue
		}
		items = append(items, item)
	}
	slices.SortStableFunc(items, func(a, b Item) int {
		if query == "" {
			if c := cmp.Compare(b.WearCount, a.WearCount); c != 0 {
				return c
			}
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if in.Limit > 0 && len(items) > in.Limit {
		items = items[:in.Limit]
	}
	out := make([]RepairPickerOption, 0, len(items))
	for _, item := range items {
		out = append(out, RepairPickerOption{Item: item, Away: item.AtRepair || away[item.ID], Shop: shops[item.ID]})
	}
	return out
}
