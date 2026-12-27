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

func TestUnitCalendarService_ListRangeMarksMain(t *testing.T) {
	t.Parallel()

	mon := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	tue := mon.AddDate(0, 0, 1)
	a, b, c := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		days     []service.OutfitDay
		wantMain []bool
	}{
		{
			name:     "the first entry of each day is main",
			days:     []service.OutfitDay{{ID: a, Day: mon}, {ID: b, Day: mon}, {ID: c, Day: tue}},
			wantMain: []bool{true, false, true},
		},
		{
			name:     "a lone entry is main",
			days:     []service.OutfitDay{{ID: a, Day: tue}},
			wantMain: []bool{true},
		},
		{
			name: "no entries",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().ListOutfitDays(mock.Anything, mon, tue).Return(tt.days, nil)

			got, err := service.NewCalendarService(store).ListRange(t.Context(), mon, tue)

			require.NoError(t, err)
			main := make([]bool, len(got))
			for i, d := range got {
				main[i] = d.Main
			}
			if len(tt.wantMain) == 0 {
				assert.Empty(t, main)
				return
			}
			assert.Equal(t, tt.wantMain, main)
		})
	}
}

func TestUnitCalendarService_MakeMain(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	ref := service.EntryRef{Day: day, ID: uuid.Must(uuid.NewV7())}
	boom := errors.New("boom")

	tests := []struct {
		name     string
		ref      service.EntryRef
		storeErr error
		wantErr  error
		noStore  bool
	}{
		{name: "the entry becomes main", ref: ref},
		{name: "an unknown entry is not found", ref: ref, storeErr: service.ErrNotFound, wantErr: service.ErrOutfitDayNotFound},
		{name: "store errors pass through", ref: ref, storeErr: boom, wantErr: boom},
		{name: "a day without an entry id is rejected", ref: service.EntryRef{Day: day}, wantErr: service.ErrOutfitDayNotFound, noStore: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			if !tt.noStore {
				store.EXPECT().SetCalendarEntryMain(mock.Anything, tt.ref).Return(tt.storeErr)
			}

			err := service.NewCalendarService(store).MakeMain(t.Context(), tt.ref)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitCalendarService_ClearOutfitFromDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	office, evening := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	officeEntry, eveningEntry := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	entries := []service.OutfitDay{{ID: officeEntry, Day: day, OutfitID: office}, {ID: eveningEntry, Day: day, OutfitID: evening}}

	tests := []struct {
		name      string
		outfitID  uuid.UUID
		wantClear *service.EntryRef
		wantErr   error
	}{
		{name: "removes only that outfit's entry", outfitID: evening, wantClear: &service.EntryRef{Day: day, ID: eveningEntry}},
		{name: "removes the main outfit's entry", outfitID: office, wantClear: &service.EntryRef{Day: day, ID: officeEntry}},
		{name: "an outfit not on the day is not found", outfitID: uuid.Must(uuid.NewV7()), wantErr: service.ErrOutfitDayNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().ListOutfitDays(mock.Anything, day, day).Return(entries, nil)
			if tt.wantClear != nil {
				store.EXPECT().ClearCalendarEntry(mock.Anything, *tt.wantClear).Return(nil)
			}

			err := service.NewCalendarService(store).ClearOutfitFromDay(t.Context(), day, tt.outfitID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
