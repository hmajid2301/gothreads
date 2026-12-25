package service

import (
	"cmp"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

type ItemSort string

const (
	ItemSortCategory      ItemSort = "category"
	ItemSortNewest        ItemSort = "newest"
	ItemSortLeastWorn     ItemSort = "least-worn"
	ItemSortMostWorn      ItemSort = "most-worn"
	ItemSortLongestUnworn ItemSort = "longest-unworn"
	ItemSortBest          ItemSort = "best"
)

func DefaultItemSort(query string) ItemSort {
	if query != "" {
		return ItemSortBest
	}
	return ItemSortCategory
}

type SortItemsInput struct {
	Items    []Item
	Sort     ItemSort
	LastWorn map[uuid.UUID]time.Time
}

func SortItems(in SortItemsInput) []Item {
	out := slices.Clone(in.Items)
	var by func(a, b Item) int
	switch in.Sort {
	case ItemSortCategory:
		by = func(a, b Item) int {
			return cmp.Or(cmp.Compare(itemCategoryRank(a.Category), itemCategoryRank(b.Category)), cmp.Compare(a.Category, b.Category))
		}
	case ItemSortNewest:
		by = func(Item, Item) int { return 0 }
	case ItemSortLeastWorn:
		by = func(a, b Item) int { return cmp.Compare(a.WearCount, b.WearCount) }
	case ItemSortMostWorn:
		by = func(a, b Item) int { return cmp.Compare(b.WearCount, a.WearCount) }
	case ItemSortLongestUnworn:
		by = func(a, b Item) int {
			// Never-worn items have the zero time, so they sort first.
			return in.LastWorn[a.ID].Compare(in.LastWorn[b.ID])
		}
	default:
		return out
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		return cmp.Or(by(a, b), b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out
}

func itemCategoryRank(category string) int {
	if i := slices.Index(ItemCategories, category); i >= 0 {
		return i
	}
	return len(ItemCategories)
}
