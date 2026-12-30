package pages

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitCalendarMonthWeeks(t *testing.T) {
	t.Parallel()

	december := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

	tests := []struct {
		name      string
		week      time.Time
		wantShown []time.Time
	}{
		{name: "the shown week is marked", week: day(12, 21), wantShown: []time.Time{day(12, 21)}},
		{name: "a week that starts in the month before is still marked", week: day(11, 30), wantShown: []time.Time{day(11, 30)}},
		{name: "a week that ends in the next month is still marked", week: day(12, 28), wantShown: []time.Time{day(12, 28)}},
		{name: "a week outside the month marks nothing", week: day(11, 16)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			weeks := CalendarMonthInput{Month: december, Week: tt.week, Today: day(12, 10)}.weeks()

			require.Len(t, weeks, 5)
			var shown []time.Time
			for _, w := range weeks {
				assert.Len(t, w.Days, 7)
				if w.Shown {
					shown = append(shown, w.Days[0].Day)
				}
			}
			assert.Equal(t, tt.wantShown, shown)
			assert.False(t, weeks[0].Days[0].InMonth, "30 November leads the grid")
			assert.True(t, weeks[1].Days[3].Today)
		})
	}
}

func TestUnitCalendarMonthDayStatus(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	entry := func(day time.Time, status service.OutfitDayStatus, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, Status: status, Items: items}
	}
	past, future := today.AddDate(0, 0, -2), today.AddDate(0, 0, 2)
	due := today.AddDate(0, 0, 5)
	atRepair := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Desert Boots", Category: "Shoes", AtRepair: true, RepairDueOn: &due}

	tests := []struct {
		name    string
		day     time.Time
		entries []service.OutfitDay
		want    monthStatus
		label   string
	}{
		{name: "a day with nothing on it has no mark", day: past, want: monthEmpty},
		{name: "a worn day gets a tick", day: past, entries: []service.OutfitDay{entry(past, service.OutfitDayWorn)}, want: monthWorn, label: "worn"},
		{name: "a planned day gets a dashed ring", day: future, entries: []service.OutfitDay{entry(future, service.OutfitDayPlanned)}, want: monthPlanned, label: "planned"},
		{
			name: "an unconfirmed plan beside a worn outfit still needs attention", day: past,
			entries: []service.OutfitDay{entry(past, service.OutfitDayPlanned), entry(past, service.OutfitDayWorn)}, want: monthAttention, label: "needs attention",
		},
		{name: "a past plan nobody confirmed needs attention", day: past, entries: []service.OutfitDay{entry(past, service.OutfitDayPlanned)}, want: monthAttention, label: "needs attention"},
		{name: "a plan with a piece at repair needs attention", day: future, entries: []service.OutfitDay{entry(future, service.OutfitDayPlanned, atRepair)}, want: monthAttention, label: "needs attention"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := dayStatus(tt.entries, tt.day, today)

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.label, got.label())
		})
	}
}
