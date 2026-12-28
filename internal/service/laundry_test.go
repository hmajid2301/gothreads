package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitItemDueForWash(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	yesterday := today.AddDate(0, 0, -1)

	tests := []struct {
		name string
		item service.Item
		want bool
	}{
		{name: "at threshold worn today", item: wornItem(2, 2, today), want: false},
		{name: "at threshold last worn yesterday", item: wornItem(2, 2, yesterday), want: true},
		{name: "at threshold with no recorded wear", item: wornItem(2, 2, time.Time{}), want: true},
		{name: "over threshold worn today", item: wornItem(3, 2, today), want: true},
		{name: "under threshold worn yesterday", item: wornItem(1, 2, yesterday), want: false},
		{name: "never worn under threshold", item: wornItem(0, 2, time.Time{}), want: false},
		{name: "in the wash", item: inWash(wornItem(0, 2, time.Time{})), want: true},
		{name: "never-wash threshold", item: wornItem(12, service.NeverWashThreshold, yesterday), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.item.DueForWash(today))
		})
	}
}

func TestUnitLaundryAtLimit(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		laundry service.Laundry
		want    bool
	}{
		{name: "under threshold", laundry: service.Laundry{WearsSinceWash: 1, Threshold: 2, LastWorn: today}, want: false},
		{name: "at threshold worn today", laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2, LastWorn: today}, want: true},
		{name: "over threshold", laundry: service.Laundry{WearsSinceWash: 3, Threshold: 2}, want: true},
		{name: "never-wash threshold", laundry: service.Laundry{WearsSinceWash: 9, Threshold: service.NeverWashThreshold}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.laundry.AtLimit())
		})
	}
}

func wornItem(wears, threshold int, lastWorn time.Time) service.Item {
	return service.Item{Laundry: service.Laundry{WearsSinceWash: wears, Threshold: threshold, LastWorn: lastWorn}}
}
