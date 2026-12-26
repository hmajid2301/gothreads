package pages

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitDayCellState(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	worn := service.OutfitDay{Status: service.OutfitDayWorn}
	planned := service.OutfitDay{Status: service.OutfitDayPlanned}

	tests := []struct {
		name      string
		day       time.Time
		entries   []service.OutfitDay
		want      cellState
		wantClass string
	}{
		{name: "worn day is a plain card", day: today.AddDate(0, 0, -1), entries: []service.OutfitDay{worn}, want: cellWorn, wantClass: "border-border-soft bg-card border-2"},
		{name: "worn and planned on one day counts as worn", day: today.AddDate(0, 0, -1), entries: []service.OutfitDay{planned, worn}, want: cellWorn, wantClass: "border-border-soft bg-card border-2"},
		{name: "planned day is dashed", day: today.AddDate(0, 0, 4), entries: []service.OutfitDay{planned}, want: cellPlanned, wantClass: "border-border border-2 border-dashed"},
		{name: "today has a hard shadow", day: today, entries: []service.OutfitDay{worn}, want: cellToday, wantClass: "border-border bg-card shadow-card border-3"},
		{name: "empty today is still today", day: today, want: cellToday, wantClass: "border-border bg-card shadow-card border-3"},
		{name: "empty future day is dashed and soft", day: today.AddDate(0, 0, 1), want: cellEmptyFuture, wantClass: "border-border-soft border-2 border-dashed"},
		{name: "empty past day is soft", day: today.AddDate(0, 0, -3), want: cellEmptyPast, wantClass: "border-border-soft border-2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := dayCellState(tt.entries, tt.day, today)

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantClass, got.boxClass())
		})
	}
}

func TestUnitDayAttention(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	due := today.AddDate(0, 0, 6)
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown Work Boots", AtRepair: true, RepairDueOn: &due}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", InWash: true}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Straight Jeans"}
	plan := func(day time.Time, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{Day: day, Status: service.OutfitDayPlanned, Items: items}
	}

	tests := []struct {
		name    string
		day     time.Time
		entries []service.OutfitDay
		want    string
	}{
		{name: "planned piece at repair", day: today.AddDate(0, 0, 4), entries: []service.OutfitDay{plan(today.AddDate(0, 0, 4), boots, jeans)}, want: "Brown Work Boots at repair"},
		{name: "planned piece in the wash tomorrow", day: today.AddDate(0, 0, 1), entries: []service.OutfitDay{plan(today.AddDate(0, 0, 1), tee, jeans)}, want: "White Crew Tee in the wash"},
		{name: "both, each named once", day: today.AddDate(0, 0, 1), entries: []service.OutfitDay{plan(today.AddDate(0, 0, 1), boots, tee), plan(today.AddDate(0, 0, 1), boots)}, want: "Brown Work Boots at repair · White Crew Tee in the wash"},
		{name: "wash only matters until tomorrow", day: today.AddDate(0, 0, 3), entries: []service.OutfitDay{plan(today.AddDate(0, 0, 3), tee)}},
		{name: "repair is back by the day", day: today.AddDate(0, 0, 7), entries: []service.OutfitDay{plan(today.AddDate(0, 0, 7), boots)}},
		{name: "worn entries need nothing", day: today, entries: []service.OutfitDay{{Day: today, Status: service.OutfitDayWorn, Items: []service.Item{boots}}}},
		{name: "past days need nothing", day: today.AddDate(0, 0, -1), entries: []service.OutfitDay{plan(today.AddDate(0, 0, -1), boots, tee)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, dayAttention(tt.entries, tt.day, today))
		})
	}
}

func TestUnitCalendarLoggedDays(t *testing.T) {
	t.Parallel()

	december := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	days := []service.OutfitDay{
		{Day: day(1), Status: service.OutfitDayWorn},
		{Day: day(1), Status: service.OutfitDayWorn},
		{Day: day(2), Status: service.OutfitDayPlanned},
		{Day: day(3), Status: service.OutfitDayWorn},
		{Day: day(28), Status: service.OutfitDayPlanned},
		{Day: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayWorn},
	}

	tests := []struct {
		name        string
		today       time.Time
		wantLogged  int
		wantElapsed int
	}{
		{name: "current month counts days up to today", today: day(26), wantLogged: 2, wantElapsed: 26},
		{name: "past month counts every day", today: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), wantLogged: 2, wantElapsed: 31},
		{name: "future month has nothing to log", today: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), wantLogged: 0, wantElapsed: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := CalendarView{Anchor: december, Today: tt.today, Grid: MonthGrid(december), Days: days}

			logged, elapsed := view.loggedDays()

			assert.Equal(t, tt.wantLogged, logged)
			assert.Equal(t, tt.wantElapsed, elapsed)
		})
	}
}
