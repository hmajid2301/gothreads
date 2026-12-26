package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationListRepairShops(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	dec := func(day int) *time.Time { return toDate(2026, time.December, day) }
	writes := []service.RepairWrite{
		{Kind: "alteration", Description: "Hem", DoneBy: "Tailor Joe", DroppedOn: dec(1), DueOn: dec(8), DoneOn: dec(8)},
		{Kind: "shoe_repair", Description: "Resole", DoneBy: "Cobbler & Co", DroppedOn: dec(2), DoneOn: dec(9)},
		{Kind: "care", Description: "Polish", DoneBy: "Me", DoneOn: dec(3)},
		{Kind: "alteration", Description: "Take in", DoneBy: " Tailor Joe ", DroppedOn: dec(4), DueOn: dec(14)},
	}
	for _, w := range writes {
		w.ItemID = env.item.ID
		_, err := env.repairs.CreateRepair(env.ctx, w)
		require.NoError(t, err)
	}

	other := createUser(t, env.pool)
	otherCtx := authContext(t.Context(), other)
	otherItem := createItem(t, otherCtx, env.items, other)
	_, err := env.repairs.CreateRepair(otherCtx, service.RepairWrite{ItemID: otherItem.ID, Kind: "repair", Description: "Theirs", DoneBy: "Secret Tailor", DoneOn: dec(1)})
	require.NoError(t, err)

	tests := []struct {
		name  string
		ctx   context.Context
		limit int
		want  []service.RepairShopRow
	}{
		{
			name:  "groups by trimmed shop, most recent first, skipping me",
			ctx:   env.ctx,
			limit: 10,
			want: []service.RepairShopRow{
				{Name: "Tailor Joe", Turnarounds: []int{7, 10}},
				{Name: "Cobbler & Co", Turnarounds: []int{}},
			},
		},
		{
			name:  "limits the shops",
			ctx:   env.ctx,
			limit: 1,
			want:  []service.RepairShopRow{{Name: "Tailor Joe", Turnarounds: []int{7, 10}}},
		},
		{
			name:  "another user only sees their own shops",
			ctx:   otherCtx,
			limit: 10,
			want:  []service.RepairShopRow{{Name: "Secret Tailor", Turnarounds: []int{}}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.repairs.ListRepairShops(tt.ctx, tt.limit)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
