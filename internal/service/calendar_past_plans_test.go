package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitOutfitDay_Unconfirmed(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		day    time.Time
		status service.OutfitDayStatus
		want   bool
	}{
		{name: "planned yesterday is not confirmed", day: today.AddDate(0, 0, -1), status: service.OutfitDayPlanned, want: true},
		{name: "planned today is still a plan", day: today, status: service.OutfitDayPlanned},
		{name: "planned tomorrow is still a plan", day: today.AddDate(0, 0, 1), status: service.OutfitDayPlanned},
		{name: "worn yesterday is confirmed", day: today.AddDate(0, 0, -1), status: service.OutfitDayWorn},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.OutfitDay{Day: tt.day, Status: tt.status}.Unconfirmed(today)

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitCalendarService_PastPlans(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	from, to := today.AddDate(0, 0, -service.PastPlansWindowDays), today.AddDate(0, 0, -1)
	older := service.OutfitDay{Day: today.AddDate(0, 0, -5), OutfitName: "Older", Status: service.OutfitDayPlanned}
	worn := service.OutfitDay{Day: today.AddDate(0, 0, -3), OutfitName: "Worn", Status: service.OutfitDayWorn}
	newer := service.OutfitDay{Day: today.AddDate(0, 0, -2), OutfitName: "Newer", Status: service.OutfitDayPlanned}
	storeErr := errors.New("boom")

	tests := []struct {
		name    string
		rows    []service.OutfitDay
		err     error
		want    []service.OutfitDay
		wantErr error
	}{
		{name: "lists unconfirmed plans newest first", rows: []service.OutfitDay{older, worn, newer}, want: []service.OutfitDay{newer, older}},
		{name: "no plans left", rows: []service.OutfitDay{worn}, want: []service.OutfitDay{}},
		{name: "wraps store errors", err: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().ListOutfitDays(mock.Anything, from, to).Return(tt.rows, tt.err)

			got, err := service.NewCalendarService(store).PastPlans(t.Context(), today)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
