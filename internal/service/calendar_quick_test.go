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

func TestUnitCalendarService_WearToday(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	otherID := uuid.Must(uuid.NewV7())
	entryID := uuid.Must(uuid.NewV7())
	key := uuid.Must(uuid.NewV4())
	boom := errors.New("boom")

	tests := []struct {
		name    string
		entries []service.OutfitDay
		setup   func(store *mocks.MockCalendarStore)
		want    service.WearTodayResult
		wantErr error
	}{
		{
			name:    "already worn returns the entry",
			entries: []service.OutfitDay{{ID: entryID, Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn}},
			want:    service.WearTodayResult{Entry: service.OutfitDay{ID: entryID, Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn, Main: true}},
			wantErr: service.ErrAlreadyWorn,
		},
		{
			name:    "a planned entry is confirmed",
			entries: []service.OutfitDay{{ID: entryID, Day: day, OutfitID: outfitID, Status: service.OutfitDayPlanned}},
			setup: func(store *mocks.MockCalendarStore) {
				store.EXPECT().ConfirmCalendarEntry(mock.Anything, service.ConfirmCalendarEntryInput{Ref: service.EntryRef{Day: day, ID: entryID}, IdempotencyKey: key}).
					Return(service.OutfitDay{ID: entryID, Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn}, nil)
			},
			want: service.WearTodayResult{Entry: service.OutfitDay{ID: entryID, Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn}},
		},
		{
			name:    "another outfit is appended as worn",
			entries: []service.OutfitDay{{ID: entryID, Day: day, OutfitID: otherID, Status: service.OutfitDayPlanned}},
			setup: func(store *mocks.MockCalendarStore) {
				store.EXPECT().SetOutfitDay(mock.Anything, service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn, Append: true, IdempotencyKey: key}).
					Return(service.OutfitDay{ID: entryID, Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn}, nil)
			},
			want: service.WearTodayResult{Entry: service.OutfitDay{ID: entryID, Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn}},
		},
		{
			name: "a missing outfit is not found",
			setup: func(store *mocks.MockCalendarStore) {
				store.EXPECT().SetOutfitDay(mock.Anything, mock.Anything).Return(service.OutfitDay{}, service.ErrNotFound)
			},
			wantErr: service.ErrOutfitNotFound,
		},
		{
			name: "store errors are wrapped",
			setup: func(store *mocks.MockCalendarStore) {
				store.EXPECT().SetOutfitDay(mock.Anything, mock.Anything).Return(service.OutfitDay{}, boom)
			},
			wantErr: boom,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().ListOutfitDays(mock.Anything, day, day).Return(tt.entries, nil)
			if tt.setup != nil {
				tt.setup(store)
			}

			got, err := service.NewCalendarService(store).WearToday(t.Context(), service.WearTodayInput{Day: day, OutfitID: outfitID, Key: key})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitQuickAgain(t *testing.T) {
	t.Parallel()

	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	oxford, chinos, denim, flannel, planned := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	entry := func(d int, outfit uuid.UUID, status service.OutfitDayStatus) service.OutfitDay {
		return service.OutfitDay{Day: day(d), OutfitID: outfit, Status: status}
	}

	tests := []struct {
		name    string
		days    []service.OutfitDay
		exclude []uuid.UUID
		want    []uuid.UUID
	}{
		{name: "no history", want: nil},
		{
			name: "newest first, one per outfit",
			days: []service.OutfitDay{entry(20, oxford, service.OutfitDayWorn), entry(21, chinos, service.OutfitDayWorn), entry(22, oxford, service.OutfitDayWorn)},
			want: []uuid.UUID{oxford, chinos},
		},
		{
			name: "skips plans and excluded outfits and keeps three",
			days: []service.OutfitDay{
				entry(18, flannel, service.OutfitDayWorn), entry(19, denim, service.OutfitDayWorn), entry(20, chinos, service.OutfitDayWorn),
				entry(21, planned, service.OutfitDayWorn), entry(22, oxford, service.OutfitDayPlanned), entry(23, oxford, service.OutfitDayWorn),
			},
			exclude: []uuid.UUID{planned},
			want:    []uuid.UUID{oxford, chinos, denim},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.QuickAgain(service.QuickAgainInput{Days: tt.days, Exclude: tt.exclude, Limit: 3})

			var ids []uuid.UUID
			for _, d := range got {
				ids = append(ids, d.OutfitID)
			}
			assert.Equal(t, tt.want, ids)
		})
	}
}
