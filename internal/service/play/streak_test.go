package play_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service/play"
)

func TestUnitDailySeed(t *testing.T) {
	t.Parallel()

	user := uuid.MustParse("01900000-0000-7000-8000-000000000001")
	base := play.SeedInput{UserID: user, Day: day(2026, 12, 26), Game: play.GamePull}

	tests := []struct {
		name string
		in   play.SeedInput
		same bool
	}{
		{name: "same inputs", in: base, same: true},
		{name: "same day at another hour", in: play.SeedInput{UserID: user, Day: time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC), Game: play.GamePull}, same: true},
		{name: "other user", in: play.SeedInput{UserID: uuid.MustParse("01900000-0000-7000-8000-000000000002"), Day: base.Day, Game: play.GamePull}},
		{name: "next day", in: play.SeedInput{UserID: user, Day: day(2026, 12, 27), Game: play.GamePull}},
		{name: "other game", in: play.SeedInput{UserID: user, Day: base.Day, Game: play.GameClosetle}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := play.DailySeed(tt.in)

			assert.Equal(t, tt.same, got == play.DailySeed(base))
		})
	}

	assert.Equal(t, uint64(0x30b4c0b3e234d35), play.DailySeed(base), "seed must not change between releases")
}

func TestUnitStreakFrom(t *testing.T) {
	t.Parallel()

	today := day(2026, 12, 26)

	tests := []struct {
		name string
		days []time.Time
		want play.Streak
	}{
		{name: "no plays", want: play.Streak{}},
		{name: "today only", days: []time.Time{today}, want: play.Streak{Current: 1, Best: 1}},
		{
			name: "run ending today",
			days: []time.Time{today, today.AddDate(0, 0, -1), today.AddDate(0, 0, -2)},
			want: play.Streak{Current: 3, Best: 3},
		},
		{
			name: "today missing, run ending yesterday still counts",
			days: []time.Time{today.AddDate(0, 0, -1), today.AddDate(0, 0, -2)},
			want: play.Streak{Current: 2, Best: 2},
		},
		{
			name: "last play two days ago breaks the streak",
			days: []time.Time{today.AddDate(0, 0, -2), today.AddDate(0, 0, -3)},
			want: play.Streak{Current: 0, Best: 2},
		},
		{
			name: "gap keeps best from older run",
			days: []time.Time{
				today, today.AddDate(0, 0, -1),
				today.AddDate(0, 0, -5), today.AddDate(0, 0, -6), today.AddDate(0, 0, -7), today.AddDate(0, 0, -8),
			},
			want: play.Streak{Current: 2, Best: 4},
		},
		{
			name: "unordered input with duplicates",
			days: []time.Time{today.AddDate(0, 0, -2), today, today.AddDate(0, 0, -1), today},
			want: play.Streak{Current: 3, Best: 3},
		},
		{
			name: "run across a month boundary",
			days: []time.Time{day(2026, 12, 1), day(2026, 11, 30), day(2026, 11, 29)},
			want: play.Streak{Current: 0, Best: 3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := play.StreakFrom(tt.days, today)

			assert.Equal(t, tt.want, got)
		})
	}
}

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
