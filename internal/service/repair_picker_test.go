package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitRepairPickerOptions(t *testing.T) {
	t.Parallel()

	blazer := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Blazer", Brand: "Drake's", WearCount: 4}
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown Work Boots", Brand: "Red Wing", WearCount: 30, AtRepair: true}
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Stone Chinos", WearCount: 12}
	archived := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Old Blazer", WearCount: 99, Archived: true}
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", WearCount: 12, AtRepair: true}
	items := []service.Item{blazer, boots, chinos, archived, shirt}
	open := []service.Repair{
		{ItemID: boots.ID, DoneBy: "Cobbler & Co"},
		{ItemID: boots.ID, DoneBy: "Older shop"},
		{ItemID: shirt.ID},
	}
	care := []service.CareItem{{Item: chinos, Wears: 12}}

	tests := []struct {
		name  string
		in    service.RepairPickerInput
		want  []service.RepairPickerOption
	}{
		{
			name: "no query puts might-need-care items first, then the rest by name",
			in:   service.RepairPickerInput{Items: items, Open: open, Care: care, Limit: 4},
			want: []service.RepairPickerOption{
				{Item: chinos, Care: &care[0]},
				{Item: boots, Away: true, Shop: "Cobbler & Co"},
				{Item: blazer},
				{Item: shirt, Away: true},
			},
		},
		{
			name: "no query without care items lists by name",
			in:   service.RepairPickerInput{Items: items, Open: open, Limit: 2},
			want: []service.RepairPickerOption{
				{Item: boots, Away: true, Shop: "Cobbler & Co"},
				{Item: blazer},
			},
		},
		{
			name: "a query ignores care items",
			in:   service.RepairPickerInput{Items: items, Care: care, Query: "chinos", Limit: 8},
			want: []service.RepairPickerOption{{Item: chinos}},
		},
		{
			name: "query matches name or brand without case, sorted by name",
			in:   service.RepairPickerInput{Items: items, Open: open, Query: "  RED wing ", Limit: 8},
			want: []service.RepairPickerOption{{Item: boots, Away: true, Shop: "Cobbler & Co"}},
		},
		{
			name: "query skips archived items",
			in:   service.RepairPickerInput{Items: items, Open: open, Query: "blazer", Limit: 8},
			want: []service.RepairPickerOption{{Item: blazer}},
		},
		{
			name: "query with no match",
			in:   service.RepairPickerInput{Items: items, Query: "parka", Limit: 8},
			want: []service.RepairPickerOption{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.RepairPickerOptions(tt.in))
		})
	}
}
