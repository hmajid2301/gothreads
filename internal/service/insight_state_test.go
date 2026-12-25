package service_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitInsightStateService_Set(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	auckland, err := time.LoadLocation("Pacific/Auckland")
	require.NoError(t, err)
	now := time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC)
	nextWeekInAuckland := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	nextWeekInUTC := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		loc      *time.Location
		input    service.SetInsightStateInput
		stored   *service.InsightState
		storeErr error
		wantErr  error
	}{
		{
			name:   "cleared with action",
			input:  service.SetInsightStateInput{Key: "stuck_wash:2026-12-20", State: service.InsightCleared, Action: "marked_washed"},
			stored: &service.InsightState{Key: "stuck_wash:2026-12-20", Rule: "stuck_wash", State: service.InsightCleared, Action: "marked_washed"},
		},
		{
			name:   "dismissed",
			input:  service.SetInsightStateInput{Key: "spend_spike:2026-12", State: service.InsightDismissed},
			stored: &service.InsightState{Key: "spend_spike:2026-12", Rule: "spend_spike", State: service.InsightDismissed},
		},
		{
			name:   "snoozed a week from today in UTC",
			input:  service.SetInsightStateInput{Key: "high_cpw:abc:2026-12", State: service.InsightSnoozed},
			stored: &service.InsightState{Key: "high_cpw:abc:2026-12", Rule: "high_cpw", State: service.InsightSnoozed, SnoozeUntil: &nextWeekInUTC},
		},
		{
			name:   "snoozed a week from today in the user's zone",
			loc:    auckland,
			input:  service.SetInsightStateInput{Key: "cold_snap:2026-12-29", State: service.InsightSnoozed},
			stored: &service.InsightState{Key: "cold_snap:2026-12-29", Rule: "cold_snap", State: service.InsightSnoozed, SnoozeUntil: &nextWeekInAuckland},
		},
		{name: "unknown rule", input: service.SetInsightStateInput{Key: "price_drop:abc", State: service.InsightCleared}, wantErr: service.ErrInvalidInsightKey},
		{name: "empty key", input: service.SetInsightStateInput{State: service.InsightCleared}, wantErr: service.ErrInvalidInsightKey},
		{name: "rule without subject", input: service.SetInsightStateInput{Key: "never_worn", State: service.InsightCleared}, wantErr: service.ErrInvalidInsightKey},
		{name: "empty subject", input: service.SetInsightStateInput{Key: "never_worn:", State: service.InsightCleared}, wantErr: service.ErrInvalidInsightKey},
		{name: "key too long", input: service.SetInsightStateInput{Key: "never_worn:" + strings.Repeat("x", 190), State: service.InsightCleared}, wantErr: service.ErrInvalidInsightKey},
		{name: "unknown state", input: service.SetInsightStateInput{Key: "never_worn:abc", State: "hidden"}, wantErr: service.ErrInvalidInsightState},
		{
			name:     "store error wrapped",
			input:    service.SetInsightStateInput{Key: "never_worn:abc", State: service.InsightCleared},
			stored:   &service.InsightState{Key: "never_worn:abc", Rule: "never_worn", State: service.InsightCleared},
			storeErr: boom,
			wantErr:  boom,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockInsightStateStore(t)
			if tt.stored != nil {
				store.EXPECT().UpsertInsightState(mock.Anything, *tt.stored).Return(*tt.stored, tt.storeErr)
			}
			ctx := t.Context()
			if tt.loc != nil {
				ctx = clock.WithLocation(ctx, tt.loc)
			}
			svc := service.NewInsightStateService(store).WithNow(func() time.Time { return now })

			got, err := svc.Set(ctx, tt.input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, *tt.stored, got)
		})
	}
}

func TestUnitInsightStateService_Undo(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")

	tests := []struct {
		name     string
		key      string
		deletes  bool
		storeErr error
		wantErr  error
	}{
		{name: "deletes the state", key: "never_worn:abc", deletes: true},
		{name: "invalid key", key: "nope", wantErr: service.ErrInvalidInsightKey},
		{name: "store error wrapped", key: "never_worn:abc", deletes: true, storeErr: boom, wantErr: boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockInsightStateStore(t)
			if tt.deletes {
				store.EXPECT().DeleteInsightState(mock.Anything, tt.key).Return(tt.storeErr)
			}

			err := service.NewInsightStateService(store).Undo(t.Context(), tt.key)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitInsightStateService_Suppressed(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	boom := errors.New("boom")

	tests := []struct {
		name     string
		states   []service.InsightState
		storeErr error
		want     map[string]bool
		wantErr  error
	}{
		{name: "none", want: map[string]bool{}},
		{
			name:   "every returned key",
			states: []service.InsightState{{Key: "never_worn:a"}, {Key: "spend_spike:2026-12"}},
			want:   map[string]bool{"never_worn:a": true, "spend_spike:2026-12": true},
		},
		{name: "store error wrapped", storeErr: boom, wantErr: boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockInsightStateStore(t)
			store.EXPECT().ListInsightStates(mock.Anything, today).Return(tt.states, tt.storeErr)

			got, err := service.NewInsightStateService(store).Suppressed(t.Context(), today)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitInsightStateService_ClearedSince(t *testing.T) {
	t.Parallel()

	london, err := time.LoadLocation("Europe/London")
	require.NoError(t, err)
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	boom := errors.New("boom")
	cleared := service.InsightState{Key: "never_worn:a", State: service.InsightCleared}
	mixed := []service.InsightState{cleared, {Key: "never_worn:b", State: service.InsightDismissed}, {Key: "never_worn:c", State: service.InsightSnoozed}}

	tests := []struct {
		name      string
		loc       *time.Location
		wantSince time.Time
		states    []service.InsightState
		storeErr  error
		want      []service.InsightState
		wantErr   error
	}{
		{name: "keeps only cleared", loc: london, wantSince: time.Date(2026, 12, 1, 0, 0, 0, 0, london), states: mixed, want: []service.InsightState{cleared}},
		{name: "starts at midnight in the user's zone", loc: tokyo, wantSince: time.Date(2026, 12, 1, 0, 0, 0, 0, tokyo), want: []service.InsightState{}},
		{name: "store error wrapped", loc: london, wantSince: time.Date(2026, 12, 1, 0, 0, 0, 0, london), storeErr: boom, wantErr: boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockInsightStateStore(t)
			store.EXPECT().ListInsightStatesSince(mock.Anything, mock.MatchedBy(func(since time.Time) bool { return since.Equal(tt.wantSince) })).
				Return(tt.states, tt.storeErr)

			got, err := service.NewInsightStateService(store).ClearedSince(clock.WithLocation(t.Context(), tt.loc), from)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
