package service

import (
	"cmp"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	HomeListLimit = 6
	NotWornDays   = 30
)

func RecentOutfits(days []OutfitDay, limit int) []Outfit {
	seen := make(map[uuid.UUID]bool, limit)
	var out []Outfit
	for i := len(days) - 1; i >= 0 && len(out) < limit; i-- {
		d := days[i]
		if seen[d.OutfitID] {
			continue
		}
		seen[d.OutfitID] = true
		out = append(out, Outfit{ID: d.OutfitID, Name: d.OutfitName})
	}
	return out
}

func DueForWash(items []Item, limit int) []Item {
	var due []Item
	for _, item := range items {
		l := item.Laundry
		if l.Threshold > NeverWashThreshold && l.WearsSinceWash >= l.Threshold {
			due = append(due, item)
		}
	}
	slices.SortStableFunc(due, func(a, b Item) int {
		return cmp.Compare(b.Laundry.WearsSinceWash-b.Laundry.Threshold, a.Laundry.WearsSinceWash-a.Laundry.Threshold)
	})
	return due[:min(len(due), limit)]
}

func NotWornSince(items []Item, lastWorn map[uuid.UUID]time.Time, cutoff time.Time, limit int) []Item {
	var out []Item
	for _, item := range items {
		if last, ok := lastWorn[item.ID]; !ok || last.Before(cutoff) {
			out = append(out, item)
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		return lastWorn[a.ID].Compare(lastWorn[b.ID])
	})
	return out[:min(len(out), limit)]
}
