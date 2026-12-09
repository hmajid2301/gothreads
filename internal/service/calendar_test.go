package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitCalendarService_SetOutfitDay(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	storeErr := errors.New("boom")

	tests := []struct {
		name      string
		day       time.Time
		status    service.OutfitDayStatus
		storeErr  error
		wantErr   error
	}{
		{name: "today is worn", day: today, status: service.OutfitDayWorn},
		{name: "past day is worn", day: today.AddDate(0, 0, -3), status: service.OutfitDayWorn},
		{name: "future day is planned", day: today.AddDate(0, 0, 1), status: service.OutfitDayPlanned},
		{name: "store not found maps to outfit not found", day: today, status: service.OutfitDayWorn, storeErr: service.ErrNotFound, wantErr: service.ErrOutfitNotFound},
		{name: "wraps other store errors", day: today, status: service.OutfitDayWorn, storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			want := service.OutfitDay{Day: tt.day, OutfitID: outfitID, OutfitName: "Work", Status: tt.status}
			store.EXPECT().
				SetOutfitDay(mock.Anything, service.SetOutfitDayParams{Day: tt.day, OutfitID: outfitID, Status: tt.status}).
				Return(want, tt.storeErr)

			got, err := service.NewCalendarService(store).SetOutfitDay(t.Context(), tt.day, today, outfitID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitCalendarService_ConfirmOutfitDay(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	storeErr := errors.New("boom")

	tests := []struct {
		name      string
		day       time.Time
		callStore bool
		storeErr  error
		wantErr   error
	}{
		{name: "today", day: today, callStore: true},
		{name: "past day", day: today.AddDate(0, 0, -3), callStore: true},
		{name: "future day rejected", day: today.AddDate(0, 0, 1), wantErr: service.ErrFutureDay},
		{name: "store not found maps to day not found", day: today, callStore: true, storeErr: service.ErrNotFound, wantErr: service.ErrOutfitDayNotFound},
		{name: "wraps other store errors", day: today, callStore: true, storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			want := service.OutfitDay{Day: tt.day, OutfitName: "Work", Status: service.OutfitDayWorn}
			if tt.callStore {
				store.EXPECT().ConfirmOutfitDay(mock.Anything, tt.day).Return(want, tt.storeErr)
			}

			got, err := service.NewCalendarService(store).ConfirmOutfitDay(t.Context(), tt.day, today)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitCalendarService_ListMonth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		month    time.Time
		wantFrom time.Time
		wantTo   time.Time
	}{
		{name: "mid month", month: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), wantFrom: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), wantTo: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)},
		{name: "leap february", month: time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC), wantFrom: time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC), wantTo: time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().ListOutfitDays(mock.Anything, tt.wantFrom, tt.wantTo).Return(nil, nil)

			_, err := service.NewCalendarService(store).ListMonth(t.Context(), tt.month)
			require.NoError(t, err)
		})
	}
}

func TestUnitCalendarService_GetDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	od := service.OutfitDay{Day: day, OutfitName: "Work"}

	tests := []struct {
		name string
		rows []service.OutfitDay
		want *service.OutfitDay
	}{
		{name: "assigned", rows: []service.OutfitDay{od}, want: &od},
		{name: "empty", rows: nil, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().ListOutfitDays(mock.Anything, day, day).Return(tt.rows, nil)

			got, err := service.NewCalendarService(store).GetDay(t.Context(), day)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
