package store_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/service/play"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationDailyPlayStore(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	plays := play.NewService(store.NewDailyPlayStore(pool))
	ctx := authContext(t.Context(), createUser(t, pool))
	strangerCtx := authContext(t.Context(), createUser(t, pool))
	today := clock.Today(t.Context())
	builds := 0
	build := func(pick string) func() dailyPick {
		return func() dailyPick { builds++; return dailyPick{Pick: pick} }
	}

	first, err := play.GetOrCreateDaily(ctx, plays, play.DailyInput[dailyPick]{Game: play.GamePull, Day: today, Build: build("navy blazer")})
	require.NoError(t, err)
	again, err := play.GetOrCreateDaily(ctx, plays, play.DailyInput[dailyPick]{Game: play.GamePull, Day: today, Build: build("grey chinos")})
	require.NoError(t, err)
	assert.Equal(t, 1, builds, "the second call reads the saved row")
	assert.Equal(t, "navy blazer", first.State.Pick)
	assert.Equal(t, first, again)
	assert.False(t, again.Completed())

	done, err := play.CompleteDaily(ctx, plays, play.CompleteInput[dailyPick]{Game: play.GamePull, Day: today, State: dailyPick{Pick: "navy blazer", Kept: true}})
	require.NoError(t, err)
	require.NotNil(t, done.CompletedAt)
	assert.True(t, done.State.Kept)
	redone, err := play.CompleteDaily(ctx, plays, play.CompleteInput[dailyPick]{Game: play.GamePull, Day: today, State: dailyPick{Pick: "navy blazer"}})
	require.NoError(t, err)
	assert.True(t, done.CompletedAt.Equal(*redone.CompletedAt), "completing again keeps the first completed_at")
	assert.False(t, redone.State.Kept)

	for _, d := range []int{1, 2, 5} {
		_, err := play.CompleteDaily(ctx, plays, play.CompleteInput[dailyPick]{Game: play.GamePull, Day: today.AddDate(0, 0, -d)})
		require.NoError(t, err)
	}
	_, err = play.GetOrCreateDaily(ctx, plays, play.DailyInput[dailyPick]{Game: play.GamePull, Day: today.AddDate(0, 0, -3), Build: build("brown loafers")})
	require.NoError(t, err)
	_, err = play.CompleteDaily(ctx, plays, play.CompleteInput[dailyPick]{Game: play.GameClosetle, Day: today.AddDate(0, 0, -4)})
	require.NoError(t, err)
	streak, err := plays.Streak(ctx, play.GamePull)
	require.NoError(t, err)
	assert.Equal(t, play.Streak{Current: 3, Best: 3}, streak, "an unfinished day breaks the run; other games don't count")

	theirStreak, err := plays.Streak(strangerCtx, play.GamePull)
	require.NoError(t, err)
	assert.Equal(t, play.Streak{}, theirStreak, "RLS hides other users' plays")
	theirs, err := play.GetOrCreateDaily(strangerCtx, plays, play.DailyInput[dailyPick]{Game: play.GamePull, Day: today, Build: build("white oxford")})
	require.NoError(t, err)
	assert.Equal(t, "white oxford", theirs.State.Pick)
	assert.False(t, theirs.Completed())
	mine, err := play.GetOrCreateDaily(ctx, plays, play.DailyInput[dailyPick]{Game: play.GamePull, Day: today, Build: build("unused")})
	require.NoError(t, err)
	assert.Equal(t, "navy blazer", mine.State.Pick, "a stranger's row doesn't touch the owner's")
}

func TestIntegrationDailyPlayChecks(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	queries := db.New(pool)
	day := pgtype.Date{Time: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC), Valid: true}

	tests := []struct {
		name  string
		game  string
		state string
	}{
		{name: "unknown game", game: "bingo", state: `{}`},
		{name: "array state", game: "pull", state: `[]`},
		{name: "scalar state", game: "pull", state: `1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := queries.InsertDailyPlay(ctx, db.InsertDailyPlayParams{Game: tt.game, Day: day, State: []byte(tt.state)})

			require.Error(t, err)
		})
	}
}

type dailyPick struct {
	Pick string `json:"pick"`
	Kept bool   `json:"kept,omitempty"`
}
