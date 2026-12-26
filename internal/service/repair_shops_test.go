package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitRepairShops(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rows []service.RepairShopRow
		want []service.RepairShop
	}{
		{name: "no shops", want: []service.RepairShop{}},
		{
			name: "median of an odd count",
			rows: []service.RepairShopRow{{Name: "Tailor Joe", Turnarounds: []int{10, 3, 7}}},
			want: []service.RepairShop{{Name: "Tailor Joe", TurnaroundDays: 7}},
		},
		{
			name: "median of an even count rounds up",
			rows: []service.RepairShopRow{{Name: "Cobbler & Co", Turnarounds: []int{4, 9}}},
			want: []service.RepairShop{{Name: "Cobbler & Co", TurnaroundDays: 7}},
		},
		{
			name: "same-day turnaround is kept",
			rows: []service.RepairShopRow{{Name: "Dry cleaner", Turnarounds: []int{0}}},
			want: []service.RepairShop{{Name: "Dry cleaner", TurnaroundDays: 0}},
		},
		{
			name: "a shop without due dates falls back to a week",
			rows: []service.RepairShopRow{{Name: "Tailor Joe", Turnarounds: []int{3}}, {Name: "New shop"}},
			want: []service.RepairShop{{Name: "Tailor Joe", TurnaroundDays: 3}, {Name: "New shop", TurnaroundDays: service.DefaultRepairTurnaroundDays}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockRepairStore(t)
			store.EXPECT().ListRepairShops(mock.Anything, service.MaxRepairShops).Return(tt.rows, nil)
			svc := service.NewRepairService(service.NewRepairServiceInput{Store: store})

			got, err := svc.RepairShops(t.Context())

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
