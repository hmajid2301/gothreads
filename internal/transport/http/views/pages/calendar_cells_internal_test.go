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
		{name: "planned day is dashed", day: today.AddDate(0, 0, 4), entries: []service.OutfitDay{planned}, want: cellPlanned, wantClass: "border-border bg-card border-2 border-dashed"},
		{name: "today has a hard shadow", day: today, entries: []service.OutfitDay{worn}, want: cellToday, wantClass: "border-border bg-card shadow-sm border-3"},
		{name: "empty today is still today", day: today, want: cellToday, wantClass: "border-border bg-card shadow-sm border-3"},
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

func TestUnitDayConflicts(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	at := func(days int) *time.Time {
		d := today.AddDate(0, 0, days)
		return &d
	}
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown Work Boots", AtRepair: true, RepairDueOn: at(6)}
	dueAfternoon := at(6).Add(15 * time.Hour)
	suit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Check Suit", AtRepair: true}
	overdue := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Waxed Jacket", AtRepair: true, RepairDueOn: at(-2)}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", InWash: true}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Straight Jeans"}
	plan := func(days int, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, days), Status: service.OutfitDayPlanned, Items: items}
	}

	tests := []struct {
		name       string
		days       int
		entries    []service.OutfitDay
		shop       string
		wantTitles []string
		wantDetail string
	}{
		{name: "boots at the cobbler two days past the day", days: 4, entries: []service.OutfitDay{plan(4, boots, jeans)}, shop: "the cobbler", wantTitles: []string{"Brown Work Boots · at the cobbler"}, wantDetail: "Due back 1 Jan, two days after this."},
		{name: "due back the day after", days: 5, entries: []service.OutfitDay{plan(5, boots)}, wantTitles: []string{"Brown Work Boots · at repair"}, wantDetail: "Due back 1 Jan, the day after this."},
		{name: "due back that day", days: 6, entries: []service.OutfitDay{plan(6, boots)}, wantTitles: []string{"Brown Work Boots · at repair"}, wantDetail: "Due back 1 Jan, the same day."},
		{name: "a long wait uses digits", days: 1, entries: []service.OutfitDay{plan(1, service.Item{ID: boots.ID, Name: boots.Name, AtRepair: true, RepairDueOn: at(20)})}, wantTitles: []string{"Brown Work Boots · at repair"}, wantDetail: "Due back 15 Jan, 19 days after this."},
		{name: "no due date", days: 2, entries: []service.OutfitDay{plan(2, suit)}, wantTitles: []string{"Navy Check Suit · at repair"}, wantDetail: "No due date yet."},
		{name: "overdue and not collected", days: 1, entries: []service.OutfitDay{plan(1, overdue)}, wantTitles: []string{"Waxed Jacket · at repair"}, wantDetail: "Was due back 24 Dec, not collected yet."},
		{name: "due back today but planned tomorrow is not overdue", days: 1, entries: []service.OutfitDay{plan(1, service.Item{ID: boots.ID, Name: boots.Name, AtRepair: true, RepairDueOn: at(0)})}, wantTitles: []string{"Brown Work Boots · at repair"}, wantDetail: "Due back today (26 Dec), not collected yet."},
		{name: "a due time past midnight still counts whole days", days: 4, entries: []service.OutfitDay{plan(4, service.Item{ID: boots.ID, Name: boots.Name, AtRepair: true, RepairDueOn: &dueAfternoon})}, wantTitles: []string{"Brown Work Boots · at repair"}, wantDetail: "Due back 1 Jan, two days after this."},
		{name: "names are never conjugated", days: 1, entries: []service.OutfitDay{plan(1, service.Item{ID: uuid.Must(uuid.NewV7()), Name: "LEVI'S 501s", InWash: true})}, wantTitles: []string{"LEVI'S 501s · in the wash"}},
		{name: "in the wash tomorrow", days: 1, entries: []service.OutfitDay{plan(1, tee, jeans)}, wantTitles: []string{"White Crew Tee · in the wash"}},
		{name: "each piece once across outfits", days: 1, entries: []service.OutfitDay{plan(1, boots, tee), plan(1, boots)}, wantTitles: []string{"Brown Work Boots · at repair", "White Crew Tee · in the wash"}, wantDetail: "Due back 1 Jan, five days after this."},
		{name: "back by the day", days: 7, entries: []service.OutfitDay{plan(7, boots)}},
		{name: "worn entries need nothing", entries: []service.OutfitDay{{Day: today, Status: service.OutfitDayWorn, Items: []service.Item{boots}}}},
		{name: "past days need nothing", days: -1, entries: []service.OutfitDay{plan(-1, boots, tee)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := DayConflicts(tt.entries, today.AddDate(0, 0, tt.days), today)

			titles := make([]string, len(got))
			for i := range got {
				got[i].Shop = tt.shop
				titles[i] = got[i].title()
			}
			assert.Equal(t, len(tt.wantTitles), len(got))
			if len(got) > 0 {
				assert.Equal(t, tt.wantTitles, titles)
				assert.Equal(t, tt.entries[0].ID, got[0].Entry.ID)
				assert.Equal(t, tt.wantDetail, got[0].detail())
			}
		})
	}
}

func TestUnitCalendarSummary(t *testing.T) {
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
		name  string
		view  CalendarView
		today time.Time
		want  calendarSummary
	}{
		{
			name: "current month counts logged days up to today and empty days after",
			view: CalendarView{Anchor: december, Grid: MonthGrid(december)}, today: day(26),
			want: calendarSummary{logged: 2, elapsed: 26, ahead: 4},
		},
		{
			name: "past month counts every day",
			view: CalendarView{Anchor: december, Grid: MonthGrid(december)}, today: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC),
			want: calendarSummary{logged: 2, elapsed: 31},
		},
		{
			name: "future month only has days to plan",
			view: CalendarView{Anchor: december, Grid: MonthGrid(december)}, today: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
			want: calendarSummary{ahead: 27},
		},
		{
			name: "week counts its own days",
			view: CalendarView{Anchor: day(27), Grid: WeekGrid(day(1)), Week: true}, today: day(2),
			want: calendarSummary{logged: 2, elapsed: 3, ahead: 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := tt.view
			view.Today, view.Days = tt.today, days

			assert.Equal(t, tt.want, view.summary())
		})
	}
}

func TestUnitCalendarFillDates(t *testing.T) {
	t.Parallel()

	december := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	days := []service.OutfitDay{
		{Day: day(12, 27), Status: service.OutfitDayWorn},
		{Day: day(12, 29), Status: service.OutfitDayPlanned},
		{Day: day(12, 29), Status: service.OutfitDayPlanned},
		{Day: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayPlanned},
	}
	dates := func(ds ...time.Time) []string {
		out := make([]string, len(ds))
		for i, d := range ds {
			out[i] = d.Format(time.DateOnly)
		}
		return out
	}

	tests := []struct {
		name    string
		view    CalendarView
		today   time.Time
		want    []string
		wantWhy string
	}{
		{
			name: "month fills its empty days after today",
			view: CalendarView{Anchor: december, Grid: MonthGrid(december)}, today: day(12, 27),
			want: dates(day(12, 28), day(12, 30), day(12, 31)),
		},
		{
			name: "week fills its empty days after today, across the month end",
			view: CalendarView{Anchor: day(12, 28), Grid: WeekGrid(day(12, 28)), Week: true}, today: day(12, 27),
			want: dates(day(12, 28), day(12, 30), day(12, 31), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)),
		},
		{
			name: "the current week starts tomorrow",
			view: CalendarView{Anchor: day(12, 27), Grid: WeekGrid(day(12, 27)), Week: true}, today: day(12, 25),
			want: dates(day(12, 26)),
		},
		{
			name: "every day ahead planned",
			view: CalendarView{Anchor: december, Grid: MonthGrid(december), Days: []service.OutfitDay{{Day: day(12, 30)}, {Day: day(12, 31)}}}, today: day(12, 29),
			wantWhy: "Every day ahead has an outfit.",
		},
		{
			name: "the last day of the month has no days ahead",
			view: CalendarView{Anchor: december, Grid: MonthGrid(december)}, today: day(12, 31),
			wantWhy: "No days left to plan this month.",
		},
		{
			name: "a past week has no days ahead",
			view: CalendarView{Anchor: day(12, 14), Grid: WeekGrid(day(12, 14)), Week: true}, today: day(12, 27),
			wantWhy: "No days left to plan this week.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := tt.view
			view.Today = tt.today
			if view.Days == nil {
				view.Days = days
			}

			got := view.FillDates()

			if len(tt.want) == 0 {
				assert.Empty(t, got)
				assert.Equal(t, tt.wantWhy, view.fillWhy())
			} else {
				assert.Equal(t, tt.want, dates(got...))
			}
			assert.Equal(t, len(got), view.summary().ahead, "the subtitle counts the days Fill fills")
		})
	}
}

func TestUnitMonthWeeks(t *testing.T) {
	t.Parallel()

	december := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

	tests := []struct {
		name      string
		today     time.Time
		wantStart time.Time
		wantNone  bool
	}{
		{name: "a Sunday belongs to the week that started on Monday", today: day(12, 27), wantStart: day(12, 21)},
		{name: "a Monday starts its own week", today: day(12, 21), wantStart: day(12, 21)},
		{name: "the leading November days share the first row", today: day(11, 30), wantStart: day(11, 30)},
		{name: "a day outside the grid marks no week", today: day(11, 20), wantNone: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			weeks := MonthWeeks(MonthGrid(december), tt.today)

			var current []time.Time
			for _, w := range weeks {
				assert.Len(t, w.Days, 7)
				if w.Current {
					current = append(current, w.Days[0])
				}
			}
			if tt.wantNone {
				assert.Empty(t, current)
				return
			}
			assert.Equal(t, []time.Time{tt.wantStart}, current)
		})
	}
}

func TestUnitCalendarEmptyDaysAhead(t *testing.T) {
	t.Parallel()

	december := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	days := []service.OutfitDay{
		{Day: day(26), Status: service.OutfitDayWorn},
		{Day: day(30), Status: service.OutfitDayPlanned},
		{Day: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayPlanned},
	}

	tests := []struct {
		name  string
		today time.Time
		want  []string
	}{
		{name: "skips planned days and stops at the month end", today: day(26), want: []string{"2026-12-27", "2026-12-28", "2026-12-29", "2026-12-31"}},
		{name: "shows five at most", today: day(10), want: []string{"2026-12-11", "2026-12-12", "2026-12-13", "2026-12-14", "2026-12-15"}},
		{name: "a future month starts on the first", today: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), want: []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05"}},
		{name: "the last day of the month has nothing ahead", today: day(31)},
		{name: "a past month has nothing ahead", today: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := CalendarView{Anchor: december, Today: tt.today, Grid: MonthGrid(december), Days: days}

			var got []string
			for _, d := range view.emptyDaysAhead() {
				got = append(got, d.Format(time.DateOnly))
			}

			assert.Equal(t, tt.want, got)
		})
	}
}
