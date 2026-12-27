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
		name     string
		day      time.Time
		replace  bool
		status   service.OutfitDayStatus
		storeErr error
		wantErr  error
	}{
		{name: "today is added as worn", day: today, status: service.OutfitDayWorn},
		{name: "past day is added as worn", day: today.AddDate(0, 0, -3), status: service.OutfitDayWorn},
		{name: "future day is added as planned", day: today.AddDate(0, 0, 1), status: service.OutfitDayPlanned},
		{name: "replace overwrites the main entry", day: today.AddDate(0, 0, 1), replace: true, status: service.OutfitDayPlanned},
		{name: "store not found maps to outfit not found", day: today, status: service.OutfitDayWorn, storeErr: service.ErrNotFound, wantErr: service.ErrOutfitNotFound},
		{name: "wraps other store errors", day: today, status: service.OutfitDayWorn, storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			want := service.OutfitDay{Day: tt.day, OutfitID: outfitID, OutfitName: "Work", Status: tt.status}
			store.EXPECT().
				SetOutfitDay(mock.Anything, service.SetOutfitDayParams{Day: tt.day, OutfitID: outfitID, Status: tt.status, Append: !tt.replace}).
				Return(want, tt.storeErr)
			calendar := service.NewCalendarService(store)

			var got service.OutfitDay
			var err error
			if tt.replace {
				got, err = calendar.ReplaceOutfitDay(t.Context(), tt.day, today, outfitID)
			} else {
				got, err = calendar.SetOutfitDay(t.Context(), tt.day, today, outfitID)
			}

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

func TestUnitCalendarService_UnlogEntry(t *testing.T) {
	t.Parallel()

	ref := service.EntryRef{Day: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), ID: uuid.Must(uuid.NewV7())}
	storeErr := errors.New("boom")

	tests := []struct {
		name     string
		outcome  service.UnlogOutcome
		storeErr error
		wantErr  error
	}{
		{name: "a logged plan goes back to planned", outcome: service.UnlogBackToPlanned},
		{name: "a direct wear is removed", outcome: service.UnlogRemoved},
		{name: "store not found maps to day not found", storeErr: service.ErrNotFound, wantErr: service.ErrOutfitDayNotFound},
		{name: "a day that isn't worn passes through", storeErr: service.ErrOutfitDayNotWorn, wantErr: service.ErrOutfitDayNotWorn},
		{name: "other store errors pass through", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().UnlogCalendarEntry(mock.Anything, ref).Return(tt.outcome, tt.storeErr)

			got, err := service.NewCalendarService(store).UnlogEntry(t.Context(), ref)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.outcome, got)
		})
	}
}

func TestUnitCalendarService_ListRange(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	to := time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	days := []service.OutfitDay{{Day: from, OutfitName: "Fit"}}

	tests := []struct {
		name    string
		err     error
		want    []service.OutfitDay
		wantErr bool
	}{
		{name: "passes the range through", want: days},
		{name: "wraps store errors", err: assert.AnError, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().ListOutfitDays(mock.Anything, from, to).Return(tt.want, tt.err)

			got, err := service.NewCalendarService(store).ListRange(t.Context(), from, to)
			if tt.wantErr {
				require.ErrorIs(t, err, tt.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitCalendarService_GetDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	od := service.OutfitDay{Day: day, OutfitName: "Work", Main: true}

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

func TestUnitCalendarService_SetDayOccasions(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	work, date := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	stored := service.OutfitDay{Day: day, OutfitName: "Work", Occasions: []service.Occasion{{ID: work, Name: "Work"}}, Main: true}

	tests := []struct {
		name      string
		ids       []uuid.UUID
		storeWith []uuid.UUID
		storeErr  error
		wantErr   error
	}{
		{name: "stores the set", ids: []uuid.UUID{work, date}, storeWith: []uuid.UUID{work, date}},
		{name: "drops duplicates and nil ids", ids: []uuid.UUID{work, uuid.Nil, work, date}, storeWith: []uuid.UUID{work, date}},
		{name: "clearing passes an empty set", ids: nil, storeWith: []uuid.UUID{}},
		{name: "a missing day is not found", ids: []uuid.UUID{work}, storeWith: []uuid.UUID{work}, storeErr: service.ErrNotFound, wantErr: service.ErrOutfitDayNotFound},
		{name: "wraps other store errors", ids: []uuid.UUID{work}, storeWith: []uuid.UUID{work}, storeErr: assert.AnError, wantErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().SetOutfitDayOccasions(mock.Anything, day, tt.storeWith).Return(tt.storeErr)
			if tt.wantErr == nil {
				store.EXPECT().ListOutfitDays(mock.Anything, day, day).Return([]service.OutfitDay{stored}, nil)
			}

			got, err := service.NewCalendarService(store).SetDayOccasions(t.Context(), day, tt.ids)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, stored, got)
		})
	}
}

func TestUnitCalendarService_SetDayItems(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tee, chinos := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	swapped := service.OutfitDay{Day: day, OutfitName: "Work", Swapped: true}

	tests := []struct {
		name      string
		items     []uuid.UUID
		storeWith []uuid.UUID
		storeErr  error
		want      service.OutfitDay
		wantErr   error
	}{
		{name: "stores the swapped set", items: []uuid.UUID{tee, chinos}, storeWith: []uuid.UUID{tee, chinos}, want: swapped},
		{name: "drops duplicates and nil ids", items: []uuid.UUID{tee, uuid.Nil, tee, chinos}, storeWith: []uuid.UUID{tee, chinos}, want: swapped},
		{name: "reset passes an empty set", items: nil, storeWith: []uuid.UUID{}, want: service.OutfitDay{Day: day, OutfitName: "Work"}},
		{name: "a missing day is not found", items: []uuid.UUID{tee}, storeWith: []uuid.UUID{tee}, storeErr: service.ErrNotFound, wantErr: service.ErrOutfitDayNotFound},
		{name: "wraps other store errors", items: []uuid.UUID{tee}, storeWith: []uuid.UUID{tee}, storeErr: assert.AnError, wantErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockCalendarStore(t)
			store.EXPECT().SetOutfitDayItems(mock.Anything, day, tt.storeWith).Return(tt.want, tt.storeErr)

			got, err := service.NewCalendarService(store).SetDayItems(t.Context(), day, tt.items)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
