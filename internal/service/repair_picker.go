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
	Care  []CareItem
	Query string
	Limit int
}

type RepairPickerOption struct {
	Item Item
	Away bool
	Shop string
	Care *CareItem
}

// Without a query the might-need-care items lead, in their own order.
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
	care := map[uuid.UUID]int{}
	if query == "" {
		for i, c := range in.Care {
			care[c.Item.ID] = i + 1
		}
	}
	rank := func(item Item) int {
		if r, ok := care[item.ID]; ok {
			return r
		}
		return len(care) + 1
	}
	slices.SortStableFunc(items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	if in.Limit > 0 && len(items) > in.Limit {
		items = items[:in.Limit]
	}
	out := make([]RepairPickerOption, 0, len(items))
	for _, item := range items {
		option := RepairPickerOption{Item: item, Away: item.AtRepair || away[item.ID], Shop: shops[item.ID]}
		if r, ok := care[item.ID]; ok {
			option.Care = &in.Care[r-1]
		}
		out = append(out, option)
	}
	return out
}
