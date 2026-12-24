package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationSumRepairCostsByItem(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	q := db.New(env.pool)
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	eur := &service.Money{Minor: 1500, Currency: "EUR"}
	for _, cost := range []*service.Money{gbp(2500), gbp(1000), eur, nil} {
		_, err := env.repairs.CreateRepair(env.ctx, service.RepairWrite{ItemID: env.item.ID, Kind: "repair", Description: "Fix", Cost: cost, DoneOn: toDate(2026, time.December, 1)})
		require.NoError(t, err)
	}
	unrepaired := createItem(t, env.ctx, env.items, env.owner)

	other := createUser(t, env.pool)
	otherCtx := authContext(t.Context(), other)
	otherItem := createItem(t, otherCtx, env.items, other)
	_, err := env.repairs.CreateRepair(otherCtx, service.RepairWrite{ItemID: otherItem.ID, Kind: "repair", Description: "Theirs", Cost: gbp(9900), DoneOn: toDate(2026, time.December, 1)})
	require.NoError(t, err)

	tests := []struct {
		name string
		ctx  context.Context
		ids  []uuid.UUID
		want []db.SumRepairCostsByItemRow
	}{
		{
			name: "groups per currency and ignores repairs without a cost",
			ctx:  env.ctx,
			ids:  []uuid.UUID{env.item.ID, unrepaired.ID},
			want: []db.SumRepairCostsByItemRow{
				{ItemID: env.item.ID, Currency: "EUR", TotalMinor: 1500, Repairs: 1},
				{ItemID: env.item.ID, Currency: "GBP", TotalMinor: 3500, Repairs: 2},
			},
		},
		{
			name: "doesn't sum another user's repairs",
			ctx:  env.ctx,
			ids:  []uuid.UUID{otherItem.ID},
		},
		{
			name: "another user can't sum the owner's repairs",
			ctx:  otherCtx,
			ids:  []uuid.UUID{env.item.ID},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := q.SumRepairCostsByItem(tt.ctx, tt.ids)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
