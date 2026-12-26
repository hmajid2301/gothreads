package play

import (
	"hash/fnv"
	"slices"
	"time"

	"github.com/google/uuid"
)

type Game string

const (
	GamePull      Game = "pull"
	GameClosetle  Game = "closetle"
	GameOnThisDay Game = "on_this_day"
)

type SeedInput struct {
	UserID uuid.UUID
	Day    time.Time
	Game   Game
}

type Streak struct {
	Current int
	Best    int
}

func DailySeed(in SeedInput) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(in.UserID[:])
	_, _ = h.Write([]byte(in.Day.Format(time.DateOnly)))
	_, _ = h.Write([]byte(in.Game))
	return h.Sum64()
}

// StreakFrom takes completed days and today as calendar days (midnight UTC, as clock.Today returns).
func StreakFrom(days []time.Time, today time.Time) Streak {
	keys := make([]string, 0, len(days))
	for _, d := range days {
		keys = append(keys, d.Format(time.DateOnly))
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)

	var s Streak
	run := 0
	var prev time.Time
	for i, k := range keys {
		d, _ := time.Parse(time.DateOnly, k)
		if i > 0 && prev.AddDate(0, 0, 1).Equal(d) {
			run++
		} else {
			run = 1
		}
		s.Best = max(s.Best, run)
		prev = d
	}
	if len(keys) > 0 && !prev.Before(today.AddDate(0, 0, -1)) {
		s.Current = run
	}
	return s
}
