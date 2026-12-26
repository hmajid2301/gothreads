package pages_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitCalendarPage(t *testing.T) {
	t.Parallel()

	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		view    pages.CalendarView
		want    []string
		missing []string
	}{
		{
			name: "month view opens days in the panel beside the grid instead of a drawer",
			view: pages.CalendarView{Anchor: month, Today: today, Selected: today, Grid: pages.MonthGrid(month), Days: []service.OutfitDay{
				{Day: today.AddDate(0, 0, -2), Status: service.OutfitDayWorn}, {Day: today.AddDate(0, 0, 2), Status: service.OutfitDayPlanned},
			}},
			want: []string{
				`id="calendar-grid"`, "grid-cols-7", `hx-get="/calendar/days/2026-12-10/edit?panel=1"`, `hx-target="#day-panel"`,
				`hx-push-url="/calendar?day=2026-12-10"`, `hx-sync="#day-panel:replace"`,
				`aria-label="Selected day"`, `id="day-panel"`, "data-day-pane", `hx-disinherit="*"`, `hx-trigger="load"`,
				`hx-post="/calendar/fill"`, `selected: &#34;2026-12-10&#34;`, `aria-label="Calendar key"`, "needs attention", "1 of 10 days logged",
			},
			missing: []string{`aria-labelledby="day-editor-title"`, `id="day-editor"`, `hx-target="#day-editor"`},
		},
		{
			name:    "week view stacks days on phones, lays them out in columns on desktop and keeps the drawer",
			view:    pages.CalendarView{Anchor: today, Today: today, Selected: today, Week: true, Grid: pages.WeekGrid(today)},
			want:    []string{"grid-cols-1 lg:grid-cols-7", `hx-get="/calendar/days/2026-12-10/edit?view=week"`, `hx-target="#day-editor"`, `aria-labelledby="day-editor-title"`},
			missing: []string{" grid-cols-7", "Calendar key", "days logged", `id="day-panel"`, "hx-push-url"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Calendar(tt.view))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitCalendarEmptyDaysList(t *testing.T) {
	t.Parallel()

	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	planned := []service.OutfitDay{{Day: time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayPlanned}}

	tests := []struct {
		name    string
		page    templ.Component
		want    []string
		missing []string
	}{
		{
			name: "month panel lists the empty days ahead with a plan button and a forecast slot",
			page: pages.Calendar(pages.CalendarView{Anchor: month, Today: today, Selected: today, Grid: pages.MonthGrid(month), Days: planned}),
			want: []string{
				`id="calendar-empty-days"`, `aria-labelledby="calendar-empty-days-title"`, "Empty days ahead", ">Sun 27<", ">Thu 31<", `id="forecast-ahead-2026-12-27"`,
				`hx-get="/calendar/forecast?days=2026-12-27,2026-12-28,2026-12-29,2026-12-31"`,
				`aria-label="Plan Sunday 27 December"`, `hx-get="/calendar/days/2026-12-27/edit?panel=1"`, `hx-push-url="/calendar?day=2026-12-27"`,
				`@click="selected = &#34;2026-12-27&#34;"`, "＋ Plan",
			},
			missing: []string{">Wed 30<", `id="forecast-ahead-2026-12-30"`},
		},
		{
			name:    "a past month keeps an empty slot for the summary to fill",
			page:    pages.Calendar(pages.CalendarView{Anchor: month, Today: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), Selected: month, Grid: pages.MonthGrid(month)}),
			want:    []string{`id="calendar-empty-days"`},
			missing: []string{"Empty days ahead", "calendar-empty-days-title"},
		},
		{
			name:    "week view has no list",
			page:    pages.Calendar(pages.CalendarView{Anchor: today, Today: today, Selected: today, Week: true, Grid: pages.WeekGrid(today)}),
			missing: []string{"calendar-empty-days"},
		},
		{
			name: "summary refreshes the list out of band",
			page: pages.CalendarSummary(pages.CalendarView{Anchor: month, Today: today, Grid: pages.MonthGrid(month), Days: planned}),
			want: []string{`id="calendar-empty-days" hx-swap-oob="true"`, ">Sun 27<"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page)
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitMonthGrid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		month     time.Time
		wantFirst string
		wantLast  string
		wantDays  int
	}{
		{name: "december 2026 starts tuesday", month: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), wantFirst: "2026-11-30", wantLast: "2027-01-03", wantDays: 35},
		{name: "february 2027 fits four weeks", month: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), wantFirst: "2027-02-01", wantLast: "2027-02-28", wantDays: 28},
		{name: "march 2026 needs six weeks", month: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), wantFirst: "2026-02-23", wantLast: "2026-04-05", wantDays: 42},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := pages.MonthGrid(tt.month)
			assert.Len(t, got, tt.wantDays)
			assert.Equal(t, tt.wantFirst, got[0].Format(time.DateOnly))
			assert.Equal(t, tt.wantLast, got[len(got)-1].Format(time.DateOnly))
			assert.Equal(t, time.Monday, got[0].Weekday())
			assert.Equal(t, time.Sunday, got[len(got)-1].Weekday())
		})
	}
}

func TestUnitWeekGrid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		day       time.Time
		wantFirst string
	}{
		{name: "monday is its own start", day: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), wantFirst: "2026-12-07"},
		{name: "sunday belongs to the week before", day: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC), wantFirst: "2026-12-07"},
		{name: "week crosses the year", day: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), wantFirst: "2026-12-28"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := pages.WeekGrid(tt.day)
			assert.Len(t, got, 7)
			assert.Equal(t, tt.wantFirst, got[0].Format(time.DateOnly))
			assert.Equal(t, time.Monday, got[0].Weekday())
			assert.Equal(t, time.Sunday, got[6].Weekday())
		})
	}
}

func TestUnitWeekTitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		day  time.Time
		want string
	}{
		{name: "same month", day: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), want: "7 – 13 December 2026"},
		{name: "crosses month", day: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), want: "30 November – 6 December 2026"},
		{name: "crosses year", day: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), want: "28 December 2026 – 3 January 2027"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, pages.WeekTitle(pages.WeekGrid(tt.day)))
		})
	}
}

func TestUnitDayCell(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	items := []service.Item{
		{Name: "Oat Knit", Category: "Tops", ImageURL: "/images/knit.png"},
		{Name: "Dark Jeans", Category: "Bottoms", ImageURL: "/images/jeans.png"},
		{Name: "Desert Boots", Category: "Shoes"},
	}
	entry := func(name string, status service.OutfitDayStatus) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: uuid.Must(uuid.NewV7()), OutfitName: name, Status: status, Items: items}
	}
	three := []service.OutfitDay{entry("Going out", service.OutfitDayWorn), entry("Lounging", service.OutfitDayWorn), entry("Sleep", service.OutfitDayWorn)}
	planned := []service.OutfitDay{entry("Office", service.OutfitDayPlanned)}
	withPhoto := entry("Photo day", service.OutfitDayWorn)
	withPhoto.Cover = "/images/day.png"
	swapped := entry("Swapped fit", service.OutfitDayWorn)
	swapped.Swapped = true
	occasions := entry("Night", service.OutfitDayWorn)
	occasions.Occasions = []service.Occasion{{ID: uuid.Must(uuid.NewV7()), Name: "Date"}, {ID: uuid.Must(uuid.NewV7()), Name: "Prayer"}}
	due := today.AddDate(0, 0, 5)
	atRepair := entry("Desk day", service.OutfitDayPlanned)
	atRepair.Day = today.AddDate(0, 0, 2)
	atRepair.Items = []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Desert Boots", Category: "Shoes", AtRepair: true, RepairDueOn: &due}}
	full := entry("Full fit", service.OutfitDayWorn)
	full.Items = []service.Item{
		{Name: "Watch", Category: "Accessories", ImageURL: "/images/watch.png"},
		{Name: "Rain Mac", Category: "Outerwear", ImageURL: "/images/mac.png", ColorSwatch: "Beige"},
		{Name: "Oat Knit", Category: "Tops", ImageURL: "/images/knit.png"},
		{Name: "Dark Jeans", Category: "Bottoms", ImageURL: "/images/jeans.png", ColorSwatch: "Navy"},
		{Name: "Runners", Category: "Shoes", ImageURL: "/images/runners.png"},
		{Name: "Belt", Category: "Accessories", ImageURL: "/images/belt.png"},
	}

	tests := []struct {
		name    string
		in      pages.DayCellInput
		want    []string
		missing []string
	}{
		{
			name: "empty past day selects itself with no chips or prompt",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true},
			want: []string{
				`aria-label="Show Tuesday 1 December"`, `hx-get="/calendar/days/2026-12-01/edit?panel=1"`, `hx-push-url="/calendar?day=2026-12-01"`, `@click="selected = &#34;2026-12-01&#34;"`,
				"border-border-soft border-2", "has-aria-pressed:outline-3",
			},
			missing: []string{"/outfits/", "＋", ":class=", "data-worn-mark"},
		},
		{
			name:    "empty future day offers to plan",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 3), Today: today, InMonth: true},
			want:    []string{"＋ Plan", ">＋</span>", "border-border-soft border-2 border-dashed", `hx-get="/calendar/days/2026-12-13/edit?panel=1"`},
			missing: []string{"data-worn-mark", "data-attention"},
		},
		{
			name:    "empty future days outside the month have no prompt",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 30), Today: today},
			missing: []string{"＋"},
		},
		{
			name:    "today gets the orange date disc and a hard shadow",
			in:      pages.DayCellInput{Day: today, Today: today, InMonth: true, Entries: []service.OutfitDay{entry("Today fit", service.OutfitDayWorn)}},
			want:    []string{"bg-primary text-ink border-border flex size-6", "shadow-card border-3", "data-worn-mark"},
			missing: []string{"ring-primary ring-2"},
		},
		{
			name:    "planned day with a piece at repair needs attention",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 2), Today: today, InMonth: true, Entries: []service.OutfitDay{atRepair}},
			want:    []string{"data-attention", `title="Desert Boots at repair"`, "⚠ Desert Boots at repair", "bg-highlight border-border", "hidden md:flex"},
			missing: []string{"data-repair-warning", "data-worn-mark"},
		},
		{
			name: "every outfit is a chip linking to its page",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: three},
			want: []string{
				"Going out", "Lounging", "Sleep",
				fmt.Sprintf(`href="/outfits/%s"`, three[0].OutfitID), fmt.Sprintf(`href="/outfits/%s"`, three[2].OutfitID),
			},
			missing: []string{"+2", "more outfits"},
		},
		{
			name: "hovering a chip lists every piece",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: three[:1]},
			want: []string{`role="tooltip"`, `x-show="peek"`, "3 pieces", ">Oat Knit</p>", ">Dark Jeans</p>", ">Desert Boots</p>"},
		},
		{
			name:    "planned day is dashed with a faded bar and the forecast slot",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 2), Today: today, InMonth: true, Entries: planned},
			want:    []string{"border-border border-2 border-dashed", `<span class="block opacity-50" data-planned-bar>`, `id="forecast-2026-12-12"`},
			missing: []string{"data-worn-mark", "data-attention", "＋"},
		},
		{
			name:    "worn day is a plain card with a mint tick, a full bar and no forecast slot",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: three},
			want:    []string{"border-border-soft bg-card border-2", "data-worn-mark", `<span class="block">`},
			missing: []string{`id="forecast-2026-12-01"`, "bg-secondary text-ink shadow-sm", "md:border-2", "opacity-50", "data-planned-bar"},
		},
		{
			name: "day photo leads the desktop preview",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: []service.OutfitDay{withPhoto}},
			want: []string{`src="/images/day.png?w=480"`},
		},
		{
			name:    "every core item gets a card and a bar segment",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: []service.OutfitDay{full}},
			want:    []string{`alt="Rain Mac"`, `alt="Oat Knit"`, `alt="Dark Jeans"`, `alt="Runners"`, "bg-swatch-soft-navy", "bg-swatch-navy"},
			missing: []string{`alt="Watch"`, `alt="Belt"`, ">+"},
		},
		{
			name: "swapped entries keep their mark",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: []service.OutfitDay{swapped}},
			want: []string{">swapped</span>"},
		},
		{
			name: "occasions show under the name",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: []service.OutfitDay{occasions}},
			want: []string{"Date · Prayer"},
		},
		{
			name:    "out of month days cannot be selected",
			in:      pages.DayCellInput{Day: day, Today: today, Entries: three},
			want:    []string{"text-muted-foreground", "Going out"},
			missing: []string{`aria-label="Show Tuesday 1 December"`},
		},
		{
			name: "week row lays chips out side by side",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, Entries: three},
			want: []string{"flex-row items-center", "flex w-80 max-w-full items-center gap-3", `<li class="max-w-full min-w-0">`, `hx-get="/calendar/days/2026-12-01/edit?view=week"`},
		},
		{
			name: "week day turns into a column on desktop with a card preview",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, Entries: three[:1]},
			want: []string{"lg:flex-col lg:items-stretch", "lg:w-full lg:flex-col", `<span class="block w-24 shrink-0 lg:hidden">`, `<span class="hidden lg:block">`},
		},
		{
			name:    "empty past week day offers to log",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true},
			want:    []string{"+ Log", "border-dashed"},
			missing: []string{"+ Plan"},
		},
		{
			name:    "empty future week day offers to plan",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 1), Today: today, InMonth: true, Week: true},
			want:    []string{"+ Plan"},
			missing: []string{"+ Log"},
		},
		{
			name:    "week day with outfits has no add prompt",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, Entries: three[:1]},
			missing: []string{"+ Log", "+ Plan"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayCell(tt.in))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitDayCellPreviews(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	entry := func(name string, prefix string) service.OutfitDay {
		return service.OutfitDay{
			ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: uuid.Must(uuid.NewV7()), OutfitName: name, Status: service.OutfitDayWorn,
			Items: []service.Item{
				{Name: prefix + " Mac", Category: "Outerwear", ImageURL: "/images/mac.png"},
				{Name: prefix + " Tee", Category: "Tops", ImageURL: "/images/tee.png"},
				{Name: prefix + " Jeans", Category: "Bottoms", ImageURL: "/images/jeans.png"},
				{Name: prefix + " Boots", Category: "Shoes", ImageURL: "/images/boots.png"},
			},
		}
	}
	office, gig := entry("Office", "Office"), entry("Gig", "Gig")
	const colourBar = "h-1.5 w-full overflow-hidden rounded-full"

	tests := []struct {
		name      string
		entries   []service.OutfitDay
		wantCount map[string]int
	}{
		{
			name:      "one entry uses the grid",
			entries:   []service.OutfitDay{office},
			wantCount: map[string]int{"w-52/100": 4, "w-28/100": 0, "w-18/25": 0, `alt="Office Mac"`: 1, `font-semibold">Office<`: 1, colourBar: 1},
		},
		{
			name:    "two entries use a strip each on desktop and stack their bars",
			entries: []service.OutfitDay{office, gig},
			wantCount: map[string]int{
				"w-52/100": 0, "w-28/100": 8, "w-18/25": 0, `alt="Office Mac"`: 1, `alt="Gig Mac"`: 1,
				`font-semibold">Office<`: 1, `font-semibold">Gig<`: 1, colourBar: 2,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayCell(pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: tt.entries}))

			for s, n := range tt.wantCount {
				assert.Equal(t, n, strings.Count(html, s), s)
			}
		})
	}
}

func TestUnitDayPane(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	work := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Work", Cover: "/images/work.png", Items: []service.Item{{Name: "Work Shirt", Category: "Tops", ImageURL: "/images/shirt.png"}}}
	gym := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Gym"}
	sleep := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Sleep"}
	date := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Date night"}
	prayer := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Friday prayer"}
	entry := func(day time.Time, o service.Outfit, status service.OutfitDayStatus) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: o.ID, OutfitName: o.Name, Status: status}
	}
	plannedToday := entry(today, sleep, service.OutfitDayPlanned)
	plannedToday.Occasions = []service.Occasion{date}
	future := today.AddDate(0, 0, 3)

	tests := []struct {
		name    string
		in      pages.DayPaneInput
		want    []string
		missing []string
	}{
		{
			name: "future day plans outfits",
			in:   pages.DayPaneInput{Day: future, Cutoff: today, Outfits: []service.Outfit{work, gym}},
			want: []string{
				"Upcoming", "Sunday 13 December", "Nothing on this day yet", `hx-post="/calendar/entries"`,
				`date: &#34;2026-12-13&#34;, outfit_ids: picked, today`, `>Plan</button>`, `alt="Work Shirt"`, "bg-surface",
				`href="/outfits/new?date=2026-12-13"`, `id="day-pane-errors"`,
			},
			missing: []string{"Wore it", "Mark worn"},
		},
		{
			name: "today offers wore it and mark worn on planned entries",
			in:   pages.DayPaneInput{Day: today, Cutoff: today, Entries: []service.OutfitDay{plannedToday}, Outfits: []service.Outfit{work, sleep}, Occasions: []service.Occasion{date, prayer}},
			want: []string{
				"Today", ">Wore it</button>", "Mark worn",
				fmt.Sprintf(`hx-post="/calendar/days/2026-12-10/entries/%s/worn"`, plannedToday.ID),
				fmt.Sprintf(`hx-delete="/calendar/days/2026-12-10/entries/%s"`, plannedToday.ID),
				fmt.Sprintf(`hx-put="/calendar/days/2026-12-10/entries/%s/occasions"`, plannedToday.ID),
				`hx-target="closest [data-day-pane]"`, "+ occasion (optional)", "Date night", "Friday prayer",
				fmt.Sprintf(`href="/outfits/%s"`, sleep.ID),
			},
		},
		{
			name: "panel keeps its mode on every write",
			in:   pages.DayPaneInput{Day: today, Cutoff: today, Panel: true, Entries: []service.OutfitDay{plannedToday}, Outfits: []service.Outfit{work}},
			want: []string{
				`hx-post="/calendar/entries?panel=1"`,
				fmt.Sprintf(`hx-post="/calendar/days/2026-12-10/entries/%s/worn?panel=1"`, plannedToday.ID),
				fmt.Sprintf(`hx-delete="/calendar/days/2026-12-10/entries/%s?panel=1"`, plannedToday.ID),
				fmt.Sprintf(`hx-put="/calendar/days/2026-12-10/entries/%s/occasions?panel=1"`, plannedToday.ID),
				`hx-get="/calendar/days/2026-12-10/edit?panel=1"`, `hx-trigger="calendar-days-filled from:body"`, `hx-target="#day-panel"`,
			},
		},
		{
			name:    "week pane posts new entries back to the week",
			in:      pages.DayPaneInput{Day: today, Cutoff: today, Week: true, Outfits: []service.Outfit{work}},
			want:    []string{`hx-post="/calendar/entries?view=week"`},
			missing: []string{"panel=1", "calendar-days-filled"},
		},
		{
			name:    "outfits already on the day are not offered again",
			in:      pages.DayPaneInput{Day: today, Cutoff: today, Entries: []service.OutfitDay{plannedToday}, Outfits: []service.Outfit{sleep, work}},
			want:    []string{`data-name="Work"`},
			missing: []string{`data-name="Sleep"`},
		},
		{
			name: "suggestions come first",
			in:   pages.DayPaneInput{Day: future, Cutoff: today, Outfits: []service.Outfit{work, gym}, Suggestions: []service.OutfitSuggestion{{Outfit: gym, Reason: "Not worn lately"}}},
			want: []string{`title="Not worn lately"`},
		},
		{
			name:    "worn entries have no mark worn button",
			in:      pages.DayPaneInput{Day: today.AddDate(0, 0, -2), Cutoff: today, Entries: []service.OutfitDay{entry(today.AddDate(0, 0, -2), work, service.OutfitDayWorn)}, Outfits: []service.Outfit{gym}},
			want:    []string{"Past", "Worn"},
			missing: []string{"Mark worn"},
		},
		{
			name:    "the old editor controls are gone",
			in:      pages.DayPaneInput{Day: today, Cutoff: today, Entries: []service.OutfitDay{plannedToday}, Outfits: []service.Outfit{work}},
			missing: []string{"Save swaps", "Add a photo", "Save as new outfit", "Label (optional)", ">Clear<"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayPane(tt.in))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
	assert.Equal(t, 1, strings.Count(render(t, pages.DayPane(tests[0].in)), `id="day-editor-title"`))
}

func TestUnitDayPaneConflicts(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	day := today.AddDate(0, 0, 4)
	due := today.AddDate(0, 0, 6)
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown Work Boots", Category: "Shoes", AtRepair: true, RepairDueOn: &due}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Straight Jeans", Category: "Bottoms"}
	chelsea := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chelsea Boots", Category: "Shoes"}
	entry := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: uuid.Must(uuid.NewV7()), OutfitName: "Rainy Commute", Status: service.OutfitDayPlanned, Items: []service.Item{boots, jeans}}
	conflict := pages.DayConflicts([]service.OutfitDay{entry}, day, today)[0]
	conflict.Shop, conflict.Swap = "the cobbler", &chelsea
	noSwap := conflict
	noSwap.Swap = nil
	swapVals := fmt.Sprintf(`hx-vals="{&#34;date&#34;:&#34;2026-12-30&#34;,&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]}"`, chelsea.ID, jeans.ID)

	tests := []struct {
		name    string
		in      pages.DayPaneInput
		want    []string
		missing []string
	}{
		{
			name: "spells out the conflict with a swap and a change",
			in:   pages.DayPaneInput{Day: day, Cutoff: today, Panel: true, Entries: []service.OutfitDay{entry}, Conflicts: []pages.DayConflict{conflict}},
			want: []string{
				`aria-label="Needs attention"`, "data-conflict", "Brown Work Boots · at the cobbler", "Due back 1 Jan, two days after this.",
				fmt.Sprintf(`hx-put="/calendar/entries/%s/items?panel=1"`, entry.ID), swapVals, "Swap for Chelsea Boots",
				`@click="$dispatch(&#39;day-change-outfit&#39;)"`, "Change outfit", "bg-highlight text-ink",
			},
			missing: []string{"data-repair-warning", "truncate", "panel&#34;"},
		},
		{
			name:    "the week drawer spells out the conflict but offers no swap",
			in:      pages.DayPaneInput{Day: day, Cutoff: today, Week: true, Entries: []service.OutfitDay{entry}, Conflicts: []pages.DayConflict{conflict}},
			want:    []string{"Brown Work Boots · at the cobbler", "Change outfit"},
			missing: []string{"Swap for", "hx-put", "data-repair-warning"},
		},
		{
			name:    "no free piece means no swap",
			in:      pages.DayPaneInput{Day: day, Cutoff: today, Panel: true, Entries: []service.OutfitDay{entry}, Conflicts: []pages.DayConflict{noSwap}},
			want:    []string{"Brown Work Boots · at the cobbler", "Change outfit"},
			missing: []string{"Swap for", "hx-put"},
		},
		{
			name:    "no conflicts, no box",
			in:      pages.DayPaneInput{Day: day, Cutoff: today, Entries: []service.OutfitDay{entry}},
			missing: []string{"data-conflict", "Needs attention", "data-repair-warning"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayPane(tt.in))
			conflicts := html
			if start := strings.Index(html, `aria-label="Needs attention"`); start >= 0 {
				conflicts = html[start:strings.Index(html, `aria-label="Outfits on this day"`)]
			}

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, conflicts, s)
			}
		})
	}
}

func TestUnitDayPaneDeck(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	work := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Work", Items: []service.Item{{Name: "Work Shirt", Category: "Tops", ImageURL: "/images/shirt.png"}}}
	gym := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Gym"}
	sleep := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Sleep"}
	suggestions := []service.OutfitSuggestion{{Outfit: work, Reason: "Never worn"}, {Outfit: gym, Reason: "Last worn 40 days ago"}, {Outfit: sleep}}

	tests := []struct {
		name    string
		in      pages.DayPaneInput
		want    []string
		missing []string
		cards   int
	}{
		{
			name: "stacks suggestions with two peeking cards",
			in:   pages.DayPaneInput{Day: today.AddDate(0, 0, 2), Cutoff: today, Suggestions: suggestions},
			want: []string{
				"data-suggestion-deck", "Suggested for this day", "1 of 3", "Never worn", "Last worn 40 days ago",
				`x-show="i === 0"`, `x-show="i === 2"`, "bg-accent absolute", "bg-secondary absolute",
				fmt.Sprintf(`&#34;%s&#34;,&#34;%s&#34;,&#34;%s&#34;`, work.ID, gym.ID, sleep.ID),
				`:hx-vals="JSON.stringify({ date: &#34;2026-12-12&#34;, outfit_ids: [ids[i]], today })"`,
				`@click="i = (i + 1) % 3"`, "Plan this", "↻</span> Next", `alt="Work Shirt"`,
			},
			cards: 3,
		},
		{
			name:    "skips outfits already on the day and drops next for a single card",
			in:      pages.DayPaneInput{Day: today, Cutoff: today, Entries: []service.OutfitDay{{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: work.ID, OutfitName: "Work"}, {ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: sleep.ID, OutfitName: "Sleep"}}, Suggestions: suggestions},
			want:    []string{"Wear this", "Last worn 40 days ago"},
			missing: []string{"Next", "1 of", "bg-accent absolute", "bg-secondary absolute"},
			cards:   1,
		},
		{
			name:    "past days log what was worn",
			in:      pages.DayPaneInput{Day: today.AddDate(0, 0, -1), Cutoff: today, Suggestions: suggestions[:2]},
			want:    []string{"Wore this", "bg-accent absolute"},
			missing: []string{"bg-secondary absolute"},
			cards:   2,
		},
		{
			name:    "no deck without suggestions",
			in:      pages.DayPaneInput{Day: today, Cutoff: today, Outfits: []service.Outfit{work}},
			missing: []string{"data-suggestion-deck", "Suggested for this day"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayPane(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, tt.cards, strings.Count(html, `x-show="i === `))
		})
	}
}

func render(t *testing.T, c templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, c.Render(t.Context(), &buf))
	return buf.String()
}
