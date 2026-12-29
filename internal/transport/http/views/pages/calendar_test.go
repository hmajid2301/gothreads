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
			name: "month view opens days in the same drawer as the week",
			view: pages.CalendarView{Anchor: month, Today: today, Selected: today, Grid: pages.MonthGrid(month), Days: []service.OutfitDay{
				{Day: today.AddDate(0, 0, -2), Status: service.OutfitDayWorn}, {Day: today.AddDate(0, 0, 2), Status: service.OutfitDayPlanned},
			}},
			want: []string{
				`id="calendar-grid"`, "grid-cols-7", `hx-get="/calendar/days/2026-12-10/edit?panel=1"`, `hx-target="#day-editor"`,
				`aria-labelledby="day-editor-title"`, `id="day-editor"`, "data-day-pane", "data-day-spotlight", "shadow-spotlight",
				`@day-editor-toggle="drawerOpen = $event.detail.open"`, `:class="drawerOpen && 'lg:pr-116'"`,
				`hx-get="/calendar?month=2026-12" hx-select="#calendar-grid" hx-target="#calendar-grid" hx-swap="outerHTML" hx-trigger="calendar-days-filled from:body, calendar-outfit-built from:body"`,
				`hx-post="/calendar/fill?month=2026-12"`, "Fill 20 empty days", `<span class="hidden htmx-request:inline">Filling 20 days…</span>`, `selected: &#34;2026-12-10&#34;`, `aria-label="Calendar key"`, "can't wear as planned", "worth a look", `hx-get="/calendar/warnings?from=2026-11-30&amp;to=2027-01-03"`, "this week", "wet day",
				`>December 2026</h1>`, `aria-label="Previous month"`, `href="/calendar?month=2027-01"`,
				`<b class="text-foreground font-semibold">1 of 10</b> days logged · <b class="text-foreground font-semibold">20</b> empty days ahead`,
				`data-this-week aria-label="This week"`,
			},
			missing: []string{`id="day-panel"`, "hx-push-url", "Empty days ahead", ">Today</a>", ">This week</span>", `hx-trigger="load" :hx-vals`},
		},
		{
			name:    "nothing to fill says why",
			view:    pages.CalendarView{Anchor: month, Today: today, Selected: today, Grid: pages.MonthGrid(month), Days: plannedFrom(today.AddDate(0, 0, 1), 21)},
			want:    []string{"Nothing to fill", `aria-describedby="calendar-fill-why"`, `id="calendar-fill-why"`, "Every day ahead has an outfit."},
			missing: []string{`hx-post="/calendar/fill`, "Filling", "empty days ahead"},
		},
		{
			name:    "a past week has no days left to fill",
			view:    pages.CalendarView{Anchor: today.AddDate(0, 0, -7), Today: today, Selected: today.AddDate(0, 0, -7), Week: true, Grid: pages.WeekGrid(today.AddDate(0, 0, -7))},
			want:    []string{"Nothing to fill", "No days left to plan this week."},
			missing: []string{"Every day ahead has an outfit."},
		},
		{
			name:    "a month away from today links back to it",
			view:    pages.CalendarView{Anchor: month.AddDate(0, 1, 0), Today: today, Selected: month.AddDate(0, 1, 0), Grid: pages.MonthGrid(month.AddDate(0, 1, 0))},
			want:    []string{`>January 2027</h1>`, `>Today</a>`, `<b class="text-foreground font-semibold">31</b> empty days to plan`},
			missing: []string{"data-this-week", "days logged"},
		},
		{
			name: "week view stacks days on phones, lays them out in columns on desktop and keeps the drawer",
			view: pages.CalendarView{Anchor: today, Today: today, Selected: today, Week: true, Grid: pages.WeekGrid(today)},
			want: []string{
				"grid-cols-1 gap-2 lg:grid-cols-7", `hx-get="/calendar/days/2026-12-10/edit?panel=1&amp;view=week"`, `hx-target="#day-editor"`, `aria-labelledby="day-editor-title"`,
				`:class="(drawerOpen &amp;&amp; selected === &#34;2026-12-10&#34; || savedDay === &#34;2026-12-10&#34;) &amp;&amp; &#39;outline-primary outline-4 outline-offset-4&#39;"`, "data-day-spotlight",
				`hx-trigger="calendar-days-filled from:body, calendar-day-changed from:body" :hx-vals="JSON.stringify({ day: selected })"`,
				`>7 – 13 December</h1>`, ">This week</span>", `aria-label="Next week"`, `<b class="text-foreground font-semibold">0 of 4</b> days logged`,
			},
			missing: []string{"Calendar key", `id="day-panel"`, "hx-push-url", ">Today</a>", "data-this-week"},
		},
		{
			name:    "another week links back to today",
			view:    pages.CalendarView{Anchor: today.AddDate(0, 0, 7), Today: today, Selected: today.AddDate(0, 0, 7), Week: true, Grid: pages.WeekGrid(today.AddDate(0, 0, 7))},
			want:    []string{`>14 – 20 December</h1>`, `href="/calendar?view=week&amp;date=2026-12-10"`, `>Today</a>`, `<b class="text-foreground font-semibold">7</b> empty days to plan`, `hx-post="/calendar/fill?view=week&amp;date=2026-12-17"`, "Fill 7 empty days"},
			missing: []string{">This week</span>"},
		},
		{
			name: "week view has a day picker for phones with the open day pressed",
			view: pages.CalendarView{Anchor: today, Today: today, Selected: today, Week: true, Grid: pages.WeekGrid(today), Days: []service.OutfitDay{
				{Day: today.AddDate(0, 0, -1), Status: service.OutfitDayWorn}, {Day: today.AddDate(0, 0, 1), Status: service.OutfitDayPlanned},
			}},
			want: []string{
				`aria-label="Pick a day"`, `data-day-pick="2026-12-10" @click="selected = &#34;2026-12-10&#34;" aria-pressed="true"`,
				`data-day-pick="2026-12-09" @click="selected = &#34;2026-12-09&#34;" aria-pressed="false"`, ">Today</span>",
				"bg-secondary border-border size-3 rounded-full border-2", "border-border size-3 rounded-full border-2 border-dashed",
				`min-w-0 max-lg:hidden" :class="{ &#39;max-lg:hidden&#39;: selected !== &#34;2026-12-09&#34; }"`, `min-w-0" :class="{ &#39;max-lg:hidden&#39;: selected !== &#34;2026-12-10&#34; }"`,
			},
			missing: []string{"at a glance"},
		},
		{
			name: "week view shows the month at a glance with the open week marked",
			view: pages.CalendarView{Anchor: today, Today: today, Selected: today, Week: true, Grid: pages.WeekGrid(today), ShowGlance: true, Glance: []service.OutfitDay{
				{Day: today.AddDate(0, 0, -8), Status: service.OutfitDayWorn, Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber", ImageURL: "/images/bomber.png"}}},
				{Day: today.AddDate(0, 0, 1), Status: service.OutfitDayPlanned, Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee", ImageURL: "/images/tee.png"}}},
			}},
			want: []string{
				`>December at a glance</h2>`, `href="/calendar?view=week&amp;date=2026-12-01" aria-label="Open the week of 30 November"`,
				`href="/calendar?view=week&amp;date=2026-12-07" aria-label="Open the week of 7 December" aria-current="true"`,
				`title="Wed 2 · Rust Bomber"`, `title="Fri 11 · Grey Tee"`, "rounded-md border-2 border-dashed", ">This week</span>", ">14 Dec – 20 Dec</span>",
			},
		},
		{
			name: "a picked day opens the drawer on load",
			view: pages.CalendarView{Anchor: today, Today: today, Selected: today.AddDate(0, 0, 2), Week: true, Open: true, Grid: pages.WeekGrid(today)},
			want: []string{
				`hx-get="/calendar/days/2026-12-12/edit?panel=1&amp;view=week" hx-trigger="load"`, `data-day-editor-fallback="day-edit-2026-12-12"`,
			},
		},
		{
			name:    "month view has no day picker or glance",
			view:    pages.CalendarView{Anchor: month, Today: today, Selected: today, Grid: pages.MonthGrid(month), ShowGlance: true},
			missing: []string{`aria-label="Pick a day"`, "at a glance", "max-lg:hidden"},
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

func TestUnitWeekHeading(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		day  time.Time
		want string
	}{
		{name: "same month", day: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), want: "21 – 27 December"},
		{name: "crosses month", day: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), want: "30 Nov – 6 Dec"},
		{name: "crosses year", day: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), want: "28 Dec – 3 Jan"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, pages.WeekHeading(pages.WeekGrid(tt.day)))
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
		{Name: "Rain Mac", Category: "Outerwear", ImageURL: "/images/mac.png", ColorSwatch: "Beige", ImageLuminance: new(float32(0.8))},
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
			name: "empty past day selects itself with no outfit or prompt",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true},
			want: []string{
				`aria-label="Show Tuesday 1 December"`, `hx-get="/calendar/days/2026-12-01/edit?panel=1"`, `hx-target="#day-editor"`, `@click="selected = &#34;2026-12-01&#34;"`,
				"border-border-soft border-2", "has-aria-pressed:outline-3",
			},
			missing: []string{"data-outfit-unit", "＋", ":class=\"{", "data-worn-mark", "hx-push-url"},
		},
		{
			name:    "empty future day offers to plan with a forecast skeleton",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 3), Today: today, InMonth: true},
			want:    []string{"＋ Plan", ">＋</span>", "border-border-soft border-2 border-dashed", `hx-get="/calendar/days/2026-12-13/edit?panel=1"`, "data-forecast-loading"},
			missing: []string{"data-worn-mark", "data-day-warnings"},
		},
		{
			name:    "days past the forecast horizon get no skeleton",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, service.ForecastDays), Today: today, InMonth: true},
			want:    []string{fmt.Sprintf(`id="forecast-%s"`, today.AddDate(0, 0, service.ForecastDays).Format(time.DateOnly))},
			missing: []string{"data-forecast-loading"},
		},
		{
			name:    "days outside the month are bare",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 30), Today: today},
			want:    []string{"border-transparent", "font-medium"},
			missing: []string{"＋", "forecast-", "aria-label="},
		},
		{
			name:    "today gets the orange date disc and a heavier border",
			in:      pages.DayCellInput{Day: today, Today: today, InMonth: true, Entries: []service.OutfitDay{entry("Today fit", service.OutfitDayWorn)}},
			want:    []string{"bg-primary text-ink border-border flex size-6", "shadow-sm border-3", "data-worn-mark", `id="forecast-2026-12-10"`},
			missing: []string{"data-more"},
		},
		{
			name:    "planned day with a piece at repair needs attention",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 2), Today: today, InMonth: true, Entries: []service.OutfitDay{atRepair}},
			want:    []string{"data-day-warnings", `title="Desert Boots at repair"`, "⚠ 1", "1 problem with this plan: Desert Boots at repair", "bg-accent border-border absolute", `id="day-warnings-2026-12-12"`},
			missing: []string{"data-repair-warning", "data-worn-mark"},
		},
		{
			name: "only the main outfit shows, the rest fold into a chip",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: three},
			want: []string{
				">Going out</span>", "+2 more", ">+2</span>", `aria-label="Show Tuesday 1 December, 3 outfits"`,
			},
			missing: []string{"Lounging", "Sleep", "/outfits/", `role="tooltip"`},
		},
		{
			name:    "planned day is dashed with a full bar and the forecast slot",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 2), Today: today, InMonth: true, Entries: planned},
			want:    []string{"border-border bg-card border-2 border-dashed", "data-planned-bar", `id="forecast-2026-12-12"`},
			missing: []string{"data-worn-mark", "data-day-warnings", "＋", "opacity-50"},
		},
		{
			name:    "worn day is a plain card with a mint tick and no forecast slot",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: three},
			want:    []string{"border-border-soft bg-card border-2", "data-worn-mark", "data-colour-bar"},
			missing: []string{`id="forecast-2026-12-01"`, "data-planned-bar"},
		},
		{
			name:    "the collage keeps fixed core slots",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: []service.OutfitDay{full}},
			want:    []string{`data-slot="outer layer"`, "/images/mac.png", "/images/knit.png", "/images/jeans.png", "/images/runners.png", "bg-swatch-navy", "bg-swatch-beige"},
			missing: []string{"/images/watch.png", "/images/belt.png", "data-empty-slot"},
		},
		{
			name: "the first occasion shows beside the name with a count",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: []service.OutfitDay{occasions}},
			want: []string{"Date +1</span>", `title="Night · Date · Prayer"`},
		},
		{
			name:    "out of month days cannot be selected",
			in:      pages.DayCellInput{Day: day, Today: today, Entries: three},
			want:    []string{"text-muted-foreground"},
			missing: []string{`aria-label="Show Tuesday 1 December`, "Going out"},
		},
		{
			name:    "week day shows the main outfit and a more chip",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, Entries: three},
			want:    []string{"data-week-slots", ">Going out</span>", "+2 more", `hx-get="/calendar/days/2026-12-01/edit?panel=1&amp;view=week"`},
			missing: []string{"Lounging", "bg-secondary text-ink shadow-sm", "data-outfit-collage"},
		},
		{
			name: "week day lays the pieces out by slot with accessories in a row underneath",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, Entries: []service.OutfitDay{full}},
			want: []string{
				`data-slot="outer layer" title="Rain Mac"`, `data-slot="top" title="Oat Knit"`, `data-slot="bottom" title="Dark Jeans"`, `data-slot="shoes" title="Runners"`,
				"bg-photo-deep", "photo-cutout", ">Layer</span>", ">Shoes</span>", "data-extras", "/images/watch.png", "/images/belt.png",
			},
			missing: []string{"data-empty-slot", "no layer"},
		},
		{
			name:    "a missing slot gets a quiet placeholder",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, Entries: three[:1]},
			want:    []string{`data-empty-slot="outer layer"`, ">no layer</span>", `data-slot="top"`, "mix-blend-multiply", `alt="Oat Knit"`},
			missing: []string{"data-extras", "no top"},
		},
		{
			name: "a week day hides on phones until it's picked",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, PhoneHidden: true},
			want: []string{`min-w-0 max-lg:hidden" :class="{ &#39;max-lg:hidden&#39;: selected !== &#34;2026-12-01&#34; }"`},
		},
		{
			name: "the picked week day shows on phones",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true},
			want: []string{`min-w-0" :class="{ &#39;max-lg:hidden&#39;: selected !== &#34;2026-12-01&#34; }"`},
		},
		{
			name:    "today in the week gets the date disc",
			in:      pages.DayCellInput{Day: today, Today: today, InMonth: true, Week: true, Entries: three[:1]},
			want:    []string{"bg-primary text-ink border-border flex size-7", "shadow-sm border-3"},
			missing: []string{"data-more"},
		},
		{
			name:    "empty past week day offers to log",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true},
			want:    []string{"＋ Log", "border-dashed"},
			missing: []string{"＋ Plan"},
		},
		{
			name:    "empty future week day offers to plan under the forecast",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 1), Today: today, InMonth: true, Week: true},
			want:    []string{"＋ Plan", "border-border text-foreground", "data-forecast-loading"},
			missing: []string{"＋ Log"},
		},
		{
			name: "an unconfirmed past week day keeps its pill on one line",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, Entries: []service.OutfitDay{{Day: day, OutfitName: "Going out", Status: service.OutfitDayPlanned}}},
			want: []string{"data-not-confirmed", "ml-auto", "whitespace-nowrap", `<span class="sr-only xl:not-sr-only">Not confirmed</span>`, `<span aria-hidden="true" class="xl:hidden">?</span>`},
		},
		{
			name:    "week day with outfits has no add prompt",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, Entries: three[:1]},
			missing: []string{"＋ Log", "＋ Plan"},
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
	mainWorn := entry(today, work, service.OutfitDayWorn)
	mainWorn.Main = true
	secondWorn := entry(today, gym, service.OutfitDayWorn)

	tests := []struct {
		name    string
		in      pages.DayPaneInput
		want    []string
		missing []string
	}{
		{
			name: "a free day leads with building a new outfit, then reusing one",
			in:   pages.DayPaneInput{Day: future, Cutoff: today, Outfits: []service.Outfit{work, gym}, Forecast: &service.Weather{TempMin: 3, TempMax: 8}},
			want: []string{
				"Upcoming", "Sunday 13 December", "data-build-first", ">Build a new outfit</span>", "For Sun 13 Dec, 3–8°C. Saved to Outfits and planned.",
				"or reuse one", "Plan outfits", `hx-post="/calendar/entries"`,
				`date: &#34;2026-12-13&#34;, outfit_ids: picked, today`, `>Plan</button>`, `aria-label="Work Shirt`, "data-outfit-collage",
				`href="/outfits/new?date=2026-12-13"`, `id="day-pane-errors"`,
			},
			missing: []string{"Wore it", "Mark worn", "＋ Build new", "Nothing planned yet.", "data-day-step"},
		},
		{
			name: "today offers wore it and mark worn on planned entries",
			in:   pages.DayPaneInput{Day: today, Cutoff: today, Entries: []service.OutfitDay{plannedToday}, Outfits: []service.Outfit{work, sleep}, Occasions: []service.Occasion{date, prayer}},
			want: []string{
				"Today", ">Wore it</button>", "Mark worn",
				fmt.Sprintf(`hx-post="/calendar/days/2026-12-10/entries/%s/worn"`, plannedToday.ID),
				fmt.Sprintf(`hx-delete="/calendar/days/2026-12-10/entries/%s"`, plannedToday.ID),
				fmt.Sprintf(`hx-put="/calendar/days/2026-12-10/entries/%s/occasions"`, plannedToday.ID),
				`hx-target="closest [data-day-pane]"`, "＋ occasion", "Date night", "Friday prayer",
				fmt.Sprintf(`href="/outfits/%s"`, sleep.ID),
			},
		},
		{
			name: "several outfits mark the main one and offer to switch",
			in:   pages.DayPaneInput{Day: today, Cutoff: today, Entries: []service.OutfitDay{mainWorn, secondWorn}, Outfits: []service.Outfit{sleep}},
			want: []string{
				`data-main aria-current="true"`, "data-main-badge", ">Main</span>", ">Make main</button>",
				fmt.Sprintf(`hx-put="/calendar/days/2026-12-10/entries/%s/main"`, secondWorn.ID), `aria-label="Make Gym the main outfit"`,
				"＋ Add another outfit", `x-show="adding"`, "Add another outfit</h4>", "adding: false",
			},
			missing: []string{fmt.Sprintf(`entries/%s/main"`, mainWorn.ID), "Make Work the main outfit"},
		},
		{
			name:    "one outfit needs no main controls but folds the picker",
			in:      pages.DayPaneInput{Day: today, Cutoff: today, Entries: []service.OutfitDay{mainWorn}, Outfits: []service.Outfit{sleep}},
			want:    []string{"＋ Add another outfit", "adding: false"},
			missing: []string{"Make main", "data-main-badge", "data-main ", `aria-current="true"`},
		},
		{
			name:    "an empty day keeps the picker open",
			in:      pages.DayPaneInput{Day: today.AddDate(0, 0, -1), Cutoff: today, Outfits: []service.Outfit{sleep}},
			want:    []string{">Build what you wore</span>", "For Wed 9 Dec. Saved to Outfits and logged.", "or reuse one", "Add outfits</h4>", "adding: true", ">Wore it</button>"},
			missing: []string{"＋ Add another outfit", `x-show="adding"`, "＋ Build new"},
		},
		{
			name: "an empty today builds what you're wearing",
			in:   pages.DayPaneInput{Day: today, Cutoff: today, Outfits: []service.Outfit{sleep}},
			want: []string{">Build what you&#39;re wearing</span>", "Saved to Outfits and logged."},
		},
		{
			name:    "a planned day keeps build new beside add another",
			in:      pages.DayPaneInput{Day: future, Cutoff: today, Entries: []service.OutfitDay{entry(future, work, service.OutfitDayPlanned)}, Outfits: []service.Outfit{gym}},
			want:    []string{"＋ Build new", "＋ Add another outfit"},
			missing: []string{"data-build-first", "or reuse one"},
		},
		{
			name:    "a missed day's suggestions ask rather than suggest",
			in:      pages.DayPaneInput{Day: today.AddDate(0, 0, -1), Cutoff: today, Outfits: []service.Outfit{work}, Suggestions: []service.OutfitSuggestion{{Outfit: gym, Reason: "Not worn lately"}}},
			want:    []string{">Maybe one of these?</h4>"},
			missing: []string{"Suggested for this day"},
		},
		{
			name: "panel keeps its mode on every write",
			in:   pages.DayPaneInput{Day: today, Cutoff: today, Panel: true, Entries: []service.OutfitDay{plannedToday}, Outfits: []service.Outfit{work}},
			want: []string{
				`hx-post="/calendar/entries?panel=1"`,
				fmt.Sprintf(`hx-post="/calendar/days/2026-12-10/entries/%s/worn?panel=1"`, plannedToday.ID),
				fmt.Sprintf(`hx-delete="/calendar/days/2026-12-10/entries/%s?panel=1"`, plannedToday.ID),
				fmt.Sprintf(`hx-put="/calendar/days/2026-12-10/entries/%s/occasions?panel=1"`, plannedToday.ID),
				"move between days",
			},
		},
		{
			name: "a month pane steps within the month over htmx and to another month by link",
			in:   pages.DayPaneInput{Day: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), Cutoff: today, Panel: true},
			want: []string{
				`href="/calendar?day=2026-12-30" data-day-step="-1" hx-get="/calendar/days/2026-12-30/edit?panel=1"`, `@click="selected = &#34;2026-12-30&#34;"`,
				`aria-label="Previous day, Wednesday 30 December"`, `href="/calendar?day=2027-01-01" data-day-step="1" aria-label="Next day, Friday 1 January"`,
			},
		},
		{
			name: "a week pane crosses into the next week by link",
			in:   pages.DayPaneInput{Day: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC), Cutoff: today, Week: true, Panel: true, Outfits: []service.Outfit{work}},
			want: []string{
				`hx-post="/calendar/entries?panel=1&amp;view=week"`, `hx-get="/calendar/days/2026-12-12/edit?panel=1&amp;view=week"`,
				`href="/calendar?view=week&amp;day=2026-12-14" data-day-step="1" aria-label`,
			},
		},
		{
			name:    "week pane outside the drawer posts new entries back to the week",
			in:      pages.DayPaneInput{Day: today, Cutoff: today, Week: true, Outfits: []service.Outfit{work}},
			want:    []string{`hx-post="/calendar/entries?view=week"`},
			missing: []string{"panel=1", "calendar-days-filled", "data-day-step"},
		},
		{
			name:    "a past day counts later wears forwards",
			in:      pages.DayPaneInput{Day: today.AddDate(0, 0, -4), Cutoff: today, Outfits: []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Later", LastWorn: today}, {ID: uuid.Must(uuid.NewV7()), Name: "Before", LastWorn: today.AddDate(0, 0, -6)}}},
			want:    []string{">Worn 4d later</span>", ">Last worn 2d ago</span>"},
			missing: []string{"-4d"},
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
			want: []string{">Not worn lately</span>"},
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
	conflict := pages.DayConflicts(service.DayWarningsInput{Entries: []service.OutfitDay{entry}, Day: day, Today: today})[0]
	conflict.Shop, conflict.Swap = "the cobbler", &chelsea
	noSwap := conflict
	noSwap.Swap = nil
	swapVals := fmt.Sprintf(`hx-vals="{&#34;date&#34;:&#34;2026-12-30&#34;,&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]}"`, chelsea.ID, jeans.ID)
	overcoat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Overcoat", Category: "Outerwear"}
	bare := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: "Errands", Status: service.OutfitDayPlanned, Items: []service.Item{jeans}}
	cold := pages.DayConflicts(service.DayWarningsInput{Entries: []service.OutfitDay{bare}, Day: day, Today: today, Forecast: &service.Weather{TempMax: 3}})[0]
	cold.Swap = &overcoat
	addVals := fmt.Sprintf(`&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]`, jeans.ID, overcoat.ID)
	trainers := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Court Sneakers", Category: "Shoes"}
	wet := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: "Weekend", Status: service.OutfitDayPlanned, Items: []service.Item{jeans, trainers}}
	rain := pages.DayConflicts(service.DayWarningsInput{Entries: []service.OutfitDay{wet}, Day: day, Today: today, Forecast: &service.Weather{TempMax: 12, PrecipChance: 80}})[0]
	rain.Swap = &chelsea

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
				`aria-label="Problems with this plan"`, "data-conflict", `data-warning="at_repair"`, "Brown Work Boots · at the cobbler", "Due back 1 Jan, two days after this.",
				fmt.Sprintf(`hx-put="/calendar/entries/%s/items?panel=1"`, entry.ID), swapVals, "Swap for Chelsea Boots",
				fmt.Sprintf(`hx-get="/calendar/entries/%s/swap?date=2026-12-30&amp;item=%s&amp;panel=1"`, entry.ID, boots.ID), "Other pieces",
				`@click="$dispatch(&#39;day-change-outfit&#39;)"`, "Change outfit", "bg-accent-light text-ink", ">⚠</span>",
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
			name: "a cold day without a layer offers to add one",
			in:   pages.DayPaneInput{Day: day, Cutoff: today, Week: true, Panel: true, Entries: []service.OutfitDay{bare}, Conflicts: []pages.DayConflict{cold}},
			want: []string{
				"3°C and no outer layer", "Add a coat or jacket.", "Add Navy Overcoat", addVals, "Other layers",
				fmt.Sprintf(`hx-get="/calendar/entries/%s/swap?date=2026-12-30&amp;add=outer&amp;panel=1&amp;view=week"`, bare.ID), "Change outfit",
			},
		},
		{
			name:    "rain on trainers is advice",
			in:      pages.DayPaneInput{Day: day, Cutoff: today, Panel: true, Entries: []service.OutfitDay{wet}, Conflicts: []pages.DayConflict{rain}},
			want:    []string{"White Court Sneakers · rain forecast", "These will get soaked.", "bg-highlight text-ink", ">💡</span>", "Swap for Chelsea Boots"},
			missing: []string{"Change outfit", "bg-accent-light"},
		},
		{
			name:    "no conflicts, no box",
			in:      pages.DayPaneInput{Day: day, Cutoff: today, Entries: []service.OutfitDay{entry}},
			missing: []string{"data-conflict", "Problems with this plan", "data-repair-warning"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayPane(tt.in))
			conflicts := html
			if start := strings.Index(html, `aria-label="Problems with this plan"`); start >= 0 {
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
				`@click="i = (i + 1) % 3"`, "Plan this", "↻</span> Next", `aria-label="Work Shirt`,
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

func plannedFrom(day time.Time, n int) []service.OutfitDay {
	days := make([]service.OutfitDay, n)
	for i := range days {
		days[i] = service.OutfitDay{Day: day.AddDate(0, 0, i), Status: service.OutfitDayPlanned}
	}
	return days
}
