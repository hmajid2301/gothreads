package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationSumRepairCosts(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	writes := []service.RepairWrite{
		{Kind: "alteration", Description: "Hem", DoneBy: "Tailor Joe", Cost: gbp(2500), DoneOn: toDate(2026, time.January, 10)},
		{Kind: "alteration", Description: "Taper", DoneBy: " Tailor Joe ", Cost: gbp(4000), DoneOn: toDate(2026, time.January, 20)},
		{Kind: "shoe_repair", Description: "Resole", DoneBy: "Cobbler & Co", Cost: gbp(8500), DoneOn: toDate(2026, time.June, 2)},
		{Kind: "care", Description: "Polish", Cost: &service.Money{Minor: 1200, Currency: "EUR"}, DoneOn: toDate(2026, time.June, 3)},
		{Kind: "care", Description: "No cost", DoneBy: "Tailor Joe", DoneOn: toDate(2026, time.March, 1)},
		{Kind: "repair", Description: "Last year", DoneBy: "Tailor Joe", Cost: gbp(9900), DoneOn: toDate(2025, time.December, 31)},
		{Kind: "repair", Description: "Still away", DoneBy: "Tailor Joe", Cost: gbp(3000), DroppedOn: toDate(2026, time.December, 1)},
	}
	for _, w := range writes {
		w.ItemID = env.item.ID
		_, err := env.repairs.CreateRepair(env.ctx, w)
		require.NoError(t, err)
	}

	other := createUser(t, env.pool)
	otherCtx := authContext(t.Context(), other)
	otherItem := createItem(t, otherCtx, env.items, other)
	_, err := env.repairs.CreateRepair(otherCtx, service.RepairWrite{ItemID: otherItem.ID, Kind: "repair", Description: "Theirs", DoneBy: "Secret Tailor", Cost: gbp(500), DoneOn: toDate(2026, time.February, 1)})
	require.NoError(t, err)

	year := service.RepairSpendRange{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	tests := []struct {
		name       string
		ctx        context.Context
		wantMonths []service.RepairMonthCost
		wantShops  []service.RepairShopCost
	}{
		{
			name: "groups the year's costed done jobs by month and trimmed shop",
			ctx:  env.ctx,
			wantMonths: []service.RepairMonthCost{
				{Month: 1, Cost: *gbp(6500), Jobs: 2},
				{Month: 6, Cost: service.Money{Minor: 1200, Currency: "EUR"}, Jobs: 1},
				{Month: 6, Cost: *gbp(8500), Jobs: 1},
			},
			wantShops: []service.RepairShopCost{
				{Shop: "Cobbler & Co", Cost: *gbp(8500), Jobs: 1},
				{Shop: "Tailor Joe", Cost: *gbp(6500), Jobs: 2},
				{Shop: "", Cost: service.Money{Minor: 1200, Currency: "EUR"}, Jobs: 1},
			},
		},
		{
			name:       "another user only sums their own jobs",
			ctx:        otherCtx,
			wantMonths: []service.RepairMonthCost{{Month: 2, Cost: *gbp(500), Jobs: 1}},
			wantShops:  []service.RepairShopCost{{Shop: "Secret Tailor", Cost: *gbp(500), Jobs: 1}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			months, err := env.repairs.SumRepairCostByMonth(tt.ctx, year)
			require.NoError(t, err)
			shops, err := env.repairs.SumRepairCostByShop(tt.ctx, year)
			require.NoError(t, err)

			assert.Equal(t, tt.wantMonths, months)
			assert.Equal(t, tt.wantShops, shops)
		})
	}
}

func TestIntegrationListRepairCareRows(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	wear := store.NewWearStore(env.pool)
	wearOn := func(item service.Item, days ...int) {
		for _, d := range days {
			_, err := wear.CreateWearEvent(env.ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: *toDate(2026, time.March, d), Source: service.WearSourceManual})
			require.NoError(t, err)
		}
	}
	repair := func(item service.Item, w service.RepairWrite) {
		w.ItemID, w.Kind, w.Description = item.ID, "repair", "Fix"
		_, err := env.repairs.CreateRepair(env.ctx, w)
		require.NoError(t, err)
	}

	never := env.item
	wearOn(never, 1, 2, 3)
	repaired := createItem(t, env.ctx, env.items, env.owner)
	wearOn(repaired, 1, 2, 10, 11, 12)
	repair(repaired, service.RepairWrite{DoneOn: toDate(2026, time.March, 1)})
	repair(repaired, service.RepairWrite{DoneOn: toDate(2026, time.March, 10)})
	away := createItem(t, env.ctx, env.items, env.owner)
	wearOn(away, 1)
	repair(away, service.RepairWrite{DroppedOn: toDate(2026, time.March, 2)})
	archived := createItem(t, env.ctx, env.items, env.owner)
	_, err := env.pool.Exec(env.ctx, `UPDATE items SET archived_at = now(), left_on = CURRENT_DATE WHERE id = $1`, archived.ID)
	require.NoError(t, err)

	other := createUser(t, env.pool)
	otherCtx := authContext(t.Context(), other)
	otherItem := createItem(t, otherCtx, env.items, other)

	tests := []struct {
		name string
		ctx  context.Context
		want []service.RepairCareRow
	}{
		{
			name: "counts wears since the last done repair, skipping away and archived items",
			ctx:  env.ctx,
			want: []service.RepairCareRow{
				{ItemID: never.ID, Wears: 3},
				{ItemID: repaired.ID, Wears: 2, LastRepairOn: toDate(2026, time.March, 10)},
			},
		},
		{
			name: "another user only sees their own items",
			ctx:  otherCtx,
			want: []service.RepairCareRow{{ItemID: otherItem.ID}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.repairs.ListRepairCareRows(tt.ctx)

			require.NoError(t, err)
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}
