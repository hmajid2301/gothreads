package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitRepairYearSpend(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) service.Money { return service.Money{Minor: minor, Currency: "GBP"} }
	eur := func(minor int64) service.Money { return service.Money{Minor: minor, Currency: "EUR"} }
	gbpCost, eurCost := gbp(8500), eur(2000)
	openOnly := true

	tests := []struct {
		name   string
		months []service.RepairMonthCost
		shops  []service.RepairShopCost
		open   []service.Repair
		want   service.RepairYearSpend
	}{
		{
			name: "nothing spent",
			want: service.RepairYearSpend{Year: 2026},
		},
		{
			name: "sums the year by month and shop, with open costs pending",
			months: []service.RepairMonthCost{
				{Month: 1, Cost: gbp(3500), Jobs: 1},
				{Month: 6, Cost: gbp(9000), Jobs: 3},
			},
			shops: []service.RepairShopCost{
				{Shop: "Tailor Joe", Cost: gbp(7900), Jobs: 3},
				{Shop: "", Cost: gbp(4600), Jobs: 1},
			},
			open: []service.Repair{{Cost: &gbpCost}, {}, {Cost: &gbpCost}},
			want: service.RepairYearSpend{
				Year: 2026, Currency: "GBP", Total: gbp(12500), Jobs: 4,
				Months:  [12]int64{0: 3500, 5: 9000},
				Shops:   []service.RepairShopSpend{{Name: "Tailor Joe", Total: gbp(7900), Jobs: 3}, {Name: "", Total: gbp(4600), Jobs: 1}},
				Pending: gbp(17000), PendingJobs: 2,
			},
		},
		{
			name: "mixed currencies keep the one with the most jobs and footnote the rest",
			months: []service.RepairMonthCost{
				{Month: 3, Cost: eur(20000), Jobs: 1},
				{Month: 3, Cost: gbp(1500), Jobs: 1},
				{Month: 4, Cost: gbp(2000), Jobs: 1},
			},
			shops: []service.RepairShopCost{
				{Shop: "Paris cobbler", Cost: eur(20000), Jobs: 1},
				{Shop: "Tailor Joe", Cost: gbp(3500), Jobs: 2},
			},
			open: []service.Repair{{Cost: &eurCost}, {Cost: &gbpCost}},
			want: service.RepairYearSpend{
				Year: 2026, Currency: "GBP", Total: gbp(3500), Jobs: 2,
				Months:          [12]int64{2: 1500, 3: 2000},
				Shops:           []service.RepairShopSpend{{Name: "Tailor Joe", Total: gbp(3500), Jobs: 2}},
				Pending:         gbp(8500),
				PendingJobs:     1,
				OtherCurrencies: []string{"EUR"},
			},
		},
		{
			name: "a tie on jobs goes to the larger total",
			months: []service.RepairMonthCost{
				{Month: 2, Cost: gbp(1000), Jobs: 1},
				{Month: 2, Cost: eur(5000), Jobs: 1},
			},
			want: service.RepairYearSpend{
				Year: 2026, Currency: "EUR", Total: eur(5000), Jobs: 1,
				Months:          [12]int64{1: 5000},
				OtherCurrencies: []string{"GBP"},
			},
		},
		{
			name: "only open costs pick the currency",
			open: []service.Repair{{Cost: &gbpCost}},
			want: service.RepairYearSpend{Year: 2026, Currency: "GBP", Pending: gbp(8500), PendingJobs: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockRepairStore(t)
			year := service.RepairSpendRange{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
			store.EXPECT().SumRepairCostByMonth(mock.Anything, year).Return(tt.months, nil)
			store.EXPECT().SumRepairCostByShop(mock.Anything, year).Return(tt.shops, nil)
			store.EXPECT().ListRepairs(mock.Anything, service.RepairFilter{Open: &openOnly, WithoutPhotos: true}).Return(tt.open, nil)
			svc := service.NewRepairService(service.NewRepairServiceInput{Store: store})

			got, err := svc.YearSpend(t.Context(), 2026)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitRepairYearSpendEmpty(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		spend service.RepairYearSpend
		want  bool
	}{
		{name: "no jobs", spend: service.RepairYearSpend{Year: 2026}, want: true},
		{name: "done jobs", spend: service.RepairYearSpend{Jobs: 1}, want: false},
		{name: "pending only", spend: service.RepairYearSpend{PendingJobs: 1}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.spend.Empty())
		})
	}
}
