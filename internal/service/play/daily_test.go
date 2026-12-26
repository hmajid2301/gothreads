package play_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/play"
	"gothreads/internal/service/play/mocks"
)

func TestUnitGetOrCreateDaily(t *testing.T) {
	t.Parallel()

	today := day(2026, 12, 26)
	saved := play.Record{Game: play.GamePull, Day: today, State: []byte(`{"pick":"saved"}`)}
	built := play.RecordInput{Game: play.GamePull, Day: today, State: []byte(`{"pick":"built"}`)}

	tests := []struct {
		name      string
		setup     func(store *mocks.MockStore)
		wantPick  string
		wantBuilt bool
		wantErr   bool
	}{
		{
			name: "existing row is returned without building",
			setup: func(store *mocks.MockStore) {
				store.EXPECT().GetDailyPlay(mock.Anything, play.GamePull, today).Return(saved, nil)
			},
			wantPick: "saved",
		},
		{
			name: "missing row is built and inserted",
			setup: func(store *mocks.MockStore) {
				store.EXPECT().GetDailyPlay(mock.Anything, play.GamePull, today).Return(play.Record{}, service.ErrNotFound)
				store.EXPECT().InsertDailyPlay(mock.Anything, built).Return(play.Record{Game: play.GamePull, Day: today, State: built.State}, true, nil)
			},
			wantPick:  "built",
			wantBuilt: true,
		},
		{
			name: "lost insert race returns the other device's row",
			setup: func(store *mocks.MockStore) {
				store.EXPECT().GetDailyPlay(mock.Anything, play.GamePull, today).Return(play.Record{}, service.ErrNotFound).Once()
				store.EXPECT().InsertDailyPlay(mock.Anything, built).Return(play.Record{}, false, nil)
				store.EXPECT().GetDailyPlay(mock.Anything, play.GamePull, today).Return(saved, nil).Once()
			},
			wantPick:  "saved",
			wantBuilt: true,
		},
		{
			name: "store error",
			setup: func(store *mocks.MockStore) {
				store.EXPECT().GetDailyPlay(mock.Anything, play.GamePull, today).Return(play.Record{}, errors.New("boom"))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockStore(t)
			tt.setup(store)
			svc := play.NewService(store)
			didBuild := false

			got, err := play.GetOrCreateDaily(t.Context(), svc, play.DailyInput[pullState]{
				Game: play.GamePull, Day: today,
				Build: func() pullState { didBuild = true; return pullState{Pick: "built"} },
			})

			assert.Equal(t, tt.wantBuilt, didBuild)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantPick, got.State.Pick)
			assert.False(t, got.Completed())
		})
	}
}

func TestUnitCompleteDaily(t *testing.T) {
	t.Parallel()

	today := day(2026, 12, 26)
	done := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	store := mocks.NewMockStore(t)
	in := play.RecordInput{Game: play.GameClosetle, Day: today, State: []byte(`{"pick":"won"}`)}
	store.EXPECT().CompleteDailyPlay(mock.Anything, in).Return(play.Record{Game: play.GameClosetle, Day: today, State: in.State, CompletedAt: &done}, nil)

	got, err := play.CompleteDaily(t.Context(), play.NewService(store), play.CompleteInput[pullState]{
		Game: play.GameClosetle, Day: today, State: pullState{Pick: "won"},
	})

	require.NoError(t, err)
	assert.True(t, got.Completed())
	assert.Equal(t, "won", got.State.Pick)
}

func TestUnitServiceStreak(t *testing.T) {
	t.Parallel()

	// 23:30 UTC on the 26th is already the 27th in Auckland and still the 26th in New York.
	now := time.Date(2026, 12, 26, 23, 30, 0, 0, time.UTC)
	completed := []time.Time{day(2026, 12, 25), day(2026, 12, 24)}

	tests := []struct {
		name string
		zone string
		want play.Streak
	}{
		{name: "new york counts yesterday", zone: "America/New_York", want: play.Streak{Current: 2, Best: 2}},
		{name: "auckland has moved a day on", zone: "Pacific/Auckland", want: play.Streak{Current: 0, Best: 2}},
		{name: "utc counts yesterday", zone: "UTC", want: play.Streak{Current: 2, Best: 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockStore(t)
			store.EXPECT().ListCompletedDays(mock.Anything, play.GamePull).Return(completed, nil)
			svc := play.NewService(store).WithNow(func() time.Time { return now })
			ctx := clock.WithLocation(t.Context(), clock.Resolve(tt.zone))

			got, err := svc.Streak(ctx, play.GamePull)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

type pullState struct {
	Pick string `json:"pick"`
}

