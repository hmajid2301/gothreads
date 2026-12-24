package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitUnavailable(t *testing.T) {
	t.Parallel()

	today := dec(12)
	due10, due14 := dec(10), dec(14)

	tests := []struct {
		name string
		item service.Item
		day  time.Time
		want bool
	}{
		{name: "repair due later: day before due", item: service.Item{AtRepair: true, RepairDueOn: &due14}, day: dec(13), want: true},
		{name: "repair due later: on due", item: service.Item{AtRepair: true, RepairDueOn: &due14}, day: dec(14), want: true},
		{name: "repair due later: day after due", item: service.Item{AtRepair: true, RepairDueOn: &due14}, day: dec(15), want: false},
		{name: "repair without due date: far future", item: service.Item{AtRepair: true}, day: dec(31), want: true},
		{name: "in wash: today", item: service.Item{InWash: true}, day: today, want: true},
		{name: "in wash: tomorrow", item: service.Item{InWash: true}, day: dec(13), want: true},
		{name: "in wash: day after tomorrow", item: service.Item{InWash: true}, day: dec(14), want: false},
		{name: "overdue: today", item: service.Item{AtRepair: true, RepairDueOn: &due10}, day: today, want: true},
		{name: "overdue: tomorrow", item: service.Item{AtRepair: true, RepairDueOn: &due10}, day: dec(13), want: true},
		{name: "overdue: two days out", item: service.Item{AtRepair: true, RepairDueOn: &due10}, day: dec(14), want: false},
		{name: "both flags: wash over, repair still away", item: service.Item{InWash: true, AtRepair: true, RepairDueOn: &due14}, day: dec(14), want: true},
		{name: "both flags: both over", item: service.Item{InWash: true, AtRepair: true, RepairDueOn: &due14}, day: dec(15), want: false},
		{name: "neither flag", item: service.Item{}, day: today, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.Unavailable(tt.item, tt.day, today))
		})
	}
}

func dec(day int) time.Time {
	return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC)
}
