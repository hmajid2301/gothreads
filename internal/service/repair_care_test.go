package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitMightNeedCare(t *testing.T) {
	t.Parallel()

	item := func(name, category string, materials ...service.Material) service.Item {
		return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category, Materials: materials}
	}
	jeans := item("Selvedge Jeans", "Bottoms")
	tee := item("White Tee", "Tops")
	boots := item("Chelsea Boots", "Shoes")
	parka := item("Navy Parka", "Outerwear")
	belt := item("Leather Belt", "Accessories", service.Material{Name: "Leather"})
	chinos := item("Stone Chinos", "Bottoms")
	archived := item("Old Boots", "Shoes")
	archived.Archived = true
	draft := item("Draft Shirt", "Tops")
	draft.IsDraft = true
	away := item("Suede Loafers", "Shoes")
	away.AtRepair = true
	resoled := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		items []service.Item
		rows  []service.RepairCareRow
		want  []service.CareItem
	}{
		{
			name:  "no rows",
			items: []service.Item{jeans},
			want:  []service.CareItem{},
		},
		{
			name:  "shoes, outerwear and leather come before more worn pieces",
			items: []service.Item{jeans, tee, boots, parka, belt},
			rows: []service.RepairCareRow{
				{ItemID: jeans.ID, Wears: 80},
				{ItemID: tee.ID, Wears: 120},
				{ItemID: boots.ID, Wears: 14, LastRepairOn: &resoled},
				{ItemID: parka.ID, Wears: 30},
				{ItemID: belt.ID, Wears: 22},
			},
			want: []service.CareItem{
				{Item: parka, Wears: 30},
				{Item: belt, Wears: 22},
				{Item: boots, Wears: 14, LastRepairOn: &resoled},
			},
		},
		{
			name:  "fills with other pieces by wears, then name",
			items: []service.Item{jeans, chinos, boots, tee},
			rows: []service.RepairCareRow{
				{ItemID: chinos.ID, Wears: 40},
				{ItemID: jeans.ID, Wears: 40},
				{ItemID: boots.ID, Wears: 12},
				{ItemID: tee.ID, Wears: 90},
			},
			want: []service.CareItem{
				{Item: boots, Wears: 12},
				{Item: tee, Wears: 90},
				{Item: jeans, Wears: 40},
			},
		},
		{
			name:  "skips lightly worn, archived, draft, away and unknown items",
			items: []service.Item{jeans, archived, draft, away, boots},
			rows: []service.RepairCareRow{
				{ItemID: jeans.ID, Wears: service.MinCareWears - 1},
				{ItemID: archived.ID, Wears: 90},
				{ItemID: draft.ID, Wears: 90},
				{ItemID: away.ID, Wears: 90},
				{ItemID: uuid.Must(uuid.NewV7()), Wears: 90},
				{ItemID: boots.ID, Wears: service.MinCareWears},
			},
			want: []service.CareItem{{Item: boots, Wears: service.MinCareWears}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockRepairStore(t)
			store.EXPECT().ListRepairCareRows(mock.Anything).Return(tt.rows, nil)
			svc := service.NewRepairService(service.NewRepairServiceInput{Store: store})

			got, err := svc.MightNeedCare(t.Context(), tt.items)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
