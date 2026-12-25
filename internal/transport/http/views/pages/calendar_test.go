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
			name: "month view has the grid and the day drawer, with no docked pane",
			view: pages.CalendarView{Anchor: month, Today: today, Selected: today, Grid: pages.MonthGrid(month)},
			want: []string{
				`id="calendar-grid"`, "grid-cols-7", `hx-get="/calendar/days/2026-12-10/edit"`, `hx-target="#day-editor"`,
				`id="day-editor" data-day-pane`, `<dialog `, `hx-post="/calendar/fill"`,
				`selected: &#34;2026-12-10&#34;`,
			},
			missing: []string{"calendar-panel", "Coming up", "day-pane-content", "w-day-pane", "wide:", "hx-trigger=\"load["},
		},
		{
			name:    "week view stacks days on phones and lays them out in columns on desktop",
			view:    pages.CalendarView{Anchor: today, Today: today, Selected: today, Week: true, Grid: pages.WeekGrid(today)},
			want:    []string{"grid-cols-1 lg:grid-cols-7", `hx-get="/calendar/days/2026-12-10/edit?view=week"`},
			missing: []string{" grid-cols-7"},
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
			name:    "empty day selects itself with no chips",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true},
			want:    []string{`aria-label="Show Tuesday 1 December"`, `hx-get="/calendar/days/2026-12-01/edit"`, `@click="selected = &#34;2026-12-01&#34;"`},
			missing: []string{"/outfits/", "+ Plan"},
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
			name:    "planned day is dashed and shows the forecast slot",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 2), Today: today, InMonth: true, Entries: planned},
			want:    []string{"border-dashed", `id="forecast-2026-12-12"`},
			missing: []string{"bg-secondary"},
		},
		{
			name:    "past days have no forecast slot",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: three},
			want:    []string{"bg-secondary text-ink"},
			missing: []string{`id="forecast-2026-12-01"`},
		},
		{
			name: "day photo leads the desktop preview",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: []service.OutfitDay{withPhoto}},
			want: []string{`src="/images/day.png?w=480"`},
		},
		{
			name:    "every core item gets a card and a bar segment",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Entries: []service.OutfitDay{full}},
			want:    []string{`alt="Rain Mac"`, `alt="Oat Knit"`, `alt="Dark Jeans"`, `alt="Runners"`, "bg-swatch-soft-navy", "bg-swatch-navy", "w-18/25"},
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

	tests := []struct {
		name      string
		entries   []service.OutfitDay
		wantCount map[string]int
	}{
		{
			name:      "one entry uses the grid",
			entries:   []service.OutfitDay{office},
			wantCount: map[string]int{"w-52/100": 4, "w-28/100": 0, `alt="Office Mac"`: 2, `font-semibold">Office<`: 1},
		},
		{
			name:    "two entries use a strip each on desktop and the first zig-zag on phones",
			entries: []service.OutfitDay{office, gig},
			wantCount: map[string]int{
				"w-52/100": 0, "w-28/100": 8, `alt="Office Mac"`: 2, `alt="Gig Mac"`: 1,
				`font-semibold">Office<`: 1, `font-semibold">Gig<`: 1, "hidden md:flex md:flex-col": 1, "rounded-full border": 4,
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
