package service

import (
	"time"

	"github.com/gofrs/uuid/v5"
)

func Unavailable(item Item, day, today time.Time) bool {
	return AwayForRepair(item, day, today) || inWashOn(item, day, today)
}

func AwayForRepair(item Item, day, today time.Time) bool {
	if !item.AtRepair {
		return false
	}
	if item.RepairDueOn == nil {
		return true
	}
	// An overdue repair that hasn't been collected stays away through tomorrow.
	until := dateOnly(*item.RepairDueOn)
	if tomorrow := dateOnly(today).AddDate(0, 0, 1); tomorrow.After(until) {
		until = tomorrow
	}
	return !dateOnly(day).After(until)
}

func inWashOn(item Item, day, today time.Time) bool {
	return item.InWash && !dateOnly(day).After(dateOnly(today).AddDate(0, 0, 1))
}

func AwayOnDay(entries []OutfitDay, day, today time.Time) []Item {
	var items []Item
	for _, e := range entries {
		if e.Status == OutfitDayPlanned {
			items = append(items, e.Items...)
		}
	}
	return AwayItems(items, day, today)
}

func AwayItems(items []Item, day, today time.Time) []Item {
	if dateOnly(day).Before(dateOnly(today)) {
		return nil
	}
	var away []Item
	seen := map[uuid.UUID]bool{}
	for _, item := range items {
		if !seen[item.ID] && AwayForRepair(item, day, today) {
			seen[item.ID] = true
			away = append(away, item)
		}
	}
	return away
}
