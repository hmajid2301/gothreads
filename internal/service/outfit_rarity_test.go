package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitOutfitService_BestSeasonWornDays(t *testing.T) {
	t.Parallel()

	work := uuid.Must(uuid.NewV7())
	gym := uuid.Must(uuid.NewV7())
	month := func(id uuid.UUID, m time.Month, days int32) db.CountOutfitWornDaysByMonthRow {
		return db.CountOutfitWornDaysByMonthRow{OutfitID: id, Month: pgtype.Date{Time: time.Date(2026, m, 1, 0, 0, 0, 0, time.UTC), Valid: true}, WornDays: days}
	}

	tests := []struct {
		name      string
		setup     func(store *mocks.MockOutfitQueries)
		assertion func(t *testing.T, got map[uuid.UUID]int, err error)
	}{
		{
			name: "sums each outfit's best season",
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().CountOutfitWornDaysByMonth(mock.Anything).Return([]db.CountOutfitWornDaysByMonthRow{
					month(work, time.March, 5), month(work, time.April, 7), month(work, time.July, 2),
					month(gym, time.September, 1),
				}, nil)
			},
			assertion: func(t *testing.T, got map[uuid.UUID]int, err error) {
				require.NoError(t, err)
				assert.Equal(t, map[uuid.UUID]int{work: 12, gym: 1}, got)
			},
		},
		{
			name: "wraps a query error",
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().CountOutfitWornDaysByMonth(mock.Anything).Return(nil, assert.AnError)
			},
			assertion: func(t *testing.T, got map[uuid.UUID]int, err error) {
				require.ErrorIs(t, err, assert.AnError)
				assert.Contains(t, err.Error(), "failed to count outfit worn days")
				assert.Nil(t, got)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			tt.setup(store)

			got, err := svc.BestSeasonWornDays(t.Context())
			tt.assertion(t, got, err)
		})
	}
}
