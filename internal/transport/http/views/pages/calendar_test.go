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
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitCalendarMultipleOutfits(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	entries := []service.OutfitDay{
		{Day: day, OutfitName: "Going out", Cover: "/images/wear.jpg", OutfitCover: "/images/outfit.jpg"},
		{Day: day, OutfitName: "Lounging", OutfitCover: "/images/lounge.jpg"},
		{Day: day, OutfitName: "Sleep"},
	}
	for _, tc := range []struct {
		name string
		week bool
		want []string
	}{
		{name: "month", want: []string{"Going out", "+2", "wear.jpg"}},
		{name: "week", week: true, want: []string{"Going out", "Lounging", "Sleep", "wear.jpg", "lounge.jpg"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := pages.Calendar(pages.CalendarView{Today: day, Anchor: day, Grid: pages.WeekGrid(day), Week: tc.week, Days: entries}).Render(t.Context(), &out)
			require.NoError(t, err)

			for _, want := range tc.want {
				assert.Contains(t, out.String(), want)
			}
			assert.NotContains(t, out.String(), "outfit.jpg")
		})
	}
}

func TestUnitDayEditorMarksEditedEntry(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	entries := []service.OutfitDay{
		{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: "Office"},
		{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: "Sofa"},
	}

	html := render(t, pages.DayEditor(pages.DayEditorInput{Day: day, Modern: true, Entries: entries, Current: &entries[1]}))

	assert.Equal(t, 1, strings.Count(html, `aria-current="true"`))
	_, after, ok := strings.Cut(html, `aria-current="true"`)
	require.True(t, ok)
	assert.Contains(t, after[:min(600, len(after))], "Sofa")
	assert.Contains(t, html, "Editing Sofa")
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

func TestUnitCalendarDrawer(t *testing.T) {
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
			name: "month view renders the editor drawer and side panel",
			view: pages.CalendarView{Anchor: month, Today: today, Grid: pages.MonthGrid(month)},
			want: []string{
				`<div id="calendar-page" hx-history="false">`,
				`id="day-editor"`, `<dialog `, `aria-labelledby="day-editor-title"`, "md:right-0", "rounded-t-card",
				`id="calendar-panel"`,
			},
			missing: []string{"show:#day-editor:top"},
		},
		{
			name:    "week view is a single-column agenda without the panel",
			view:    pages.CalendarView{Anchor: today, Today: today, Week: true, Grid: pages.WeekGrid(today)},
			want:    []string{`id="calendar-grid"`, "grid-cols-1"},
			missing: []string{"md:grid-cols-7", `id="calendar-panel"`, `hidden md:block">Mon</div>`},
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

func TestUnitCalendarPanel(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	todayOD := service.OutfitDay{Day: today, OutfitID: outfitID, OutfitName: "Work", Status: service.OutfitDayWorn}
	forecast := map[string]service.Weather{
		"2026-12-16": {Code: 61, TempMin: 6.8, TempMax: 9.6, PrecipChance: 45},
		"2026-12-18": {Code: 0, TempMax: 12},
	}

	tests := []struct {
		name    string
		in      pages.CalendarPanelInput
		want    []string
		missing []string
	}{
		{
			name: "today card shows the outfit and weather",
			in:   pages.CalendarPanelInput{Today: today, Days: []service.OutfitDay{todayOD}, Forecast: forecast},
			want: []string{"Today", "Work", "Worn today", "Rain, 7–10°C, 45% chance of rain"},
		},
		{
			name:    "empty coming days offer a plan button",
			in:      pages.CalendarPanelInput{Today: today, Forecast: forecast},
			want:    []string{"+ Plan", "Coming up", "Nothing planned yet."},
			missing: []string{"Work"},
		},
		{
			name: "fill button renders when outfits are available",
			in:   pages.CalendarPanelInput{Today: today, Forecast: forecast, Fill: true},
			want: []string{"✨ Fill empty days", `hx-post="/calendar/fill"`},
		},
		{
			name:    "no fill button without not-worn outfits",
			in:      pages.CalendarPanelInput{Today: today, Forecast: forecast},
			missing: []string{"Fill empty days"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.CalendarPanel(tt.in))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitDayEditor(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cutoff := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	outfits := []service.Outfit{{ID: outfitID, Name: "Work"}}
	planned := &service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Work", Status: service.OutfitDayPlanned}
	worn := &service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Work", Status: service.OutfitDayWorn}

	tests := []struct {
		name        string
		in          pages.DayEditorInput
		want        []string
		missing     []string
		wantSubmits int
	}{
		{
			name:        "planned past day closes the drawer on success",
			in:          pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits, Current: planned},
			want:        []string{`id="day-editor-title"`, "if ($event.detail.successful) close()", "Wore it"},
			missing:     []string{`x-data="{ open: true }"`},
			wantSubmits: 1,
		},
		{
			name:        "photo uploads on pick without a second submit button",
			in:          pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits, Current: worn},
			want:        []string{`hx-trigger="change"`, `name="image"`},
			missing:     []string{">Upload</button>"},
			wantSubmits: 1,
		},
		{
			name: "suggestions show the outfit and reason with a plan action",
			in:   pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits, Current: worn, Suggestions: []service.OutfitSuggestion{{Outfit: outfits[0], Reason: "Last worn 44 days ago"}}},
			want: []string{
				`aria-label="Suggested outfits"`,
				"Last worn 44 days ago",
				`hx-put="/calendar/days/2026-12-01"`,
				"All outfits",
				"Build new",
				`href="/outfits/new?date=2026-12-01"`,
				"Log wear",
				`aria-label="Search outfits"`,
			},
			wantSubmits: 1,
		},
		{
			name:        "no suggestions means no suggestion list",
			in:          pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits},
			missing:     []string{`aria-label="Suggested outfits"`},
			wantSubmits: 1,
		},
		{
			name:        "day with an outfit links to it",
			in:          pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits, Current: worn},
			want:        []string{fmt.Sprintf(`href="/outfits/%s"`, outfitID), "View Work →"},
			wantSubmits: 1,
		},
		{
			name:        "empty day has no outfit link",
			in:          pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits},
			missing:     []string{"View Work"},
			wantSubmits: 1,
		},
		{
			name: "no outfits links to the builder",
			in:   pages.DayEditorInput{Day: day, WornCutoff: cutoff},
			want: []string{"/outfits/new"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayEditor(tt.in))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, tt.wantSubmits, strings.Count(html, `type="submit"`))
		})
	}
}

func TestUnitDayEditorSwaps(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cutoff := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Black Tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Jeans", Category: "Bottoms"}
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chinos", Category: "Bottoms"}
	shorts := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Old Shorts", Category: "Bottoms", Archived: true}
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops"}
	all := []service.Item{tee, jeans, chinos, shorts, shirt}
	outfits := []service.Outfit{{ID: outfitID, Name: "Work"}}
	day1 := func(swapped bool) *service.OutfitDay {
		return &service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Work", Status: service.OutfitDayWorn, Items: []service.Item{tee, jeans}, Swapped: swapped}
	}

	tests := []struct {
		name    string
		in      pages.DayEditorInput
		want    []string
		missing []string
	}{
		{
			name: "each item swaps within its category",
			in:   pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits, Current: day1(false), Items: all},
			want: []string{
				`hx-put="/calendar/days/2026-12-01/items"`, `hx-ext="ignore:json-enc"`,
				`aria-label="Swap Dark Jeans"`, `aria-label="Swap Black Tee"`,
				fmt.Sprintf(`<option value="%s" selected>Dark Jeans</option>`, jeans.ID),
				fmt.Sprintf(`<option value="%s">Chinos</option>`, chinos.ID),
				fmt.Sprintf(`<option value="%s">Oxford Shirt</option>`, shirt.ID),
				`<option value="">Remove</option>`, "Save swaps",
			},
			missing: []string{"Old Shorts", "Reset to outfit", "Save as new outfit"},
		},
		{
			name: "a swapped day can reset or be saved as an outfit",
			in:   pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits, Current: day1(true), Items: all},
			want: []string{
				`hx-delete="/calendar/days/2026-12-01/items"`, "Reset to outfit",
				`hx-post="/calendar/days/2026-12-01/save-outfit"`, "Save as new outfit",
			},
		},
		{
			name: "a single stored outfit keeps date-only swap routes",
			in: func() pages.DayEditorInput {
				od := day1(true)
				od.ID = uuid.Must(uuid.NewV7())
				return pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits, Current: od, Entries: []service.OutfitDay{*od}, Items: all}
			}(),
			want:    []string{`hx-put="/calendar/days/2026-12-01/items"`, `hx-delete="/calendar/days/2026-12-01/items"`, `hx-post="/calendar/days/2026-12-01/save-outfit"`},
			missing: []string{"/entries/"},
		},
		{
			name:    "an empty day has nothing to swap",
			in:      pages.DayEditorInput{Day: day, WornCutoff: cutoff, Outfits: outfits, Items: all},
			missing: []string{"Save swaps", "/items"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayEditor(tt.in))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitDayOccasionPicker(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	work := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Work"}
	date := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Date"}
	old := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Old job", Archived: true}

	tests := []struct {
		name      string
		in        pages.DayOccasionPickerInput
		wantIn    []string
		notWantIn []string
	}{
		{
			name: "ticks selected occasions",
			in:   pages.DayOccasionPickerInput{Day: day, Occasions: []service.Occasion{date, work}, Selected: []service.Occasion{work}},
			wantIn: []string{
				`hx-put="/calendar/days/2026-12-01/occasions"`,
				`value="` + work.ID.String() + `" checked`,
				`value="` + date.ID.String() + `" class`,
				`name="new"`,
				"Friday prayer",
				`hx-trigger="change target:.occasion-toggle, submit"`,
			},
			notWantIn: []string{"from:find"},
		},
		{
			name:   "archived selected occasion stays visible",
			in:     pages.DayOccasionPickerInput{Day: day, Occasions: []service.Occasion{work, old}, Selected: []service.Occasion{old}},
			wantIn: []string{"Old job", `value="` + old.ID.String() + `" checked`},
		},
		{
			name:      "no occasions yet still offers the input",
			in:        pages.DayOccasionPickerInput{Day: day, Week: true},
			wantIn:    []string{`name="new"`, "/occasions?view=week"},
			notWantIn: []string{`role="group"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.DayOccasionPicker(tt.in))
			for _, s := range tt.wantIn {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWantIn {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitDayCellOccasions(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	occasion := func(name string) service.Occasion {
		return service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: name}
	}

	tests := []struct {
		name      string
		occasions []service.Occasion
		week      bool
		wantIn    []string
		notWantIn []string
	}{
		{name: "none", notWantIn: []string{`aria-label="Occasions"`}},
		{name: "two fit", occasions: []service.Occasion{occasion("Date"), occasion("Work")}, wantIn: []string{"Date", "Work"}, notWantIn: []string{"+1"}},
		{name: "three overflow", occasions: []service.Occasion{occasion("Date"), occasion("Prayer"), occasion("Work")}, wantIn: []string{"Date", "Prayer", "+1", "bg-card text-text text-2xs"}, notWantIn: []string{">Work<", "bg-card text-ink"}},
		{name: "week view", week: true, occasions: []service.Occasion{occasion("Work")}, wantIn: []string{"Work", `aria-label="Occasions"`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			od := &service.OutfitDay{Day: day, OutfitName: "Fit", Status: service.OutfitDayWorn, Occasions: tt.occasions}
			html := render(t, pages.DayCell(pages.DayCellInput{Day: day, Today: day, OutfitDay: od, InMonth: true, Week: tt.week}))
			for _, s := range tt.wantIn {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWantIn {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitDayCell(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	items := []service.Item{
		{Name: "Oat Knit", Category: "Tops", ImageURL: "/images/knit.png"},
		{Name: "Olive Beanie", Category: "Accessories", ImageURL: "/images/beanie.png"},
		{Name: "Grey Scarf", Category: "Accessories", ImageURL: "/images/scarf.png"},
		{Name: "Dark Jeans", Category: "Bottoms", ImageURL: "/images/jeans.png"},
		{Name: "Desert Boots", Category: "Shoes"},
	}
	worn := service.OutfitDay{Day: day, OutfitID: outfitID, OutfitName: "Cold Morning Walk", Status: service.OutfitDayWorn, Items: items}
	planned := worn
	planned.Status = service.OutfitDayPlanned
	photo := worn
	photo.Cover = "/images/day.png"
	bare := worn
	bare.Items = []service.Item{{Name: "Plain Tee", Category: "Tops"}}
	swapped := worn
	swapped.Swapped = true

	tests := []struct {
		name      string
		in        pages.DayCellInput
		want      []string
		missing   []string
		wantMatch []string
		wantOnce  []string
	}{
		{
			name:    "empty day has no preview or popover",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true},
			want:    []string{`aria-label="Edit Tuesday 1 December"`},
			missing: []string{"x-data", "/outfits/"},
		},
		{
			name:    "day with an outfit opens the editor",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &worn},
			want:    []string{`hx-get="/calendar/days/2026-12-01/edit"`},
			missing: []string{`title="View outfit"`},
		},
		{
			name: "month shows readable name above a photo fan",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &worn},
			want: []string{
				`aria-label="Edit Tuesday 1 December"`,
				`line-clamp-2 text-xs font-semibold md:text-sm">Cold Morning Walk</span>`,
				"relative block aspect-square",
				`src="/images/knit.png?w=480"`, `src="/images/scarf.png?w=480"`,
			},
			missing: []string{`src="/images/jeans.png?w=480" alt="Dark Jeans" class="border-border bg-card aspect-square`},
		},
		{
			name:    "planned day keeps dashed border and label",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &planned},
			want:    []string{"border-dashed", "Planned", "Cold Morning Walk"},
			missing: []string{"bg-secondary"},
		},
		{
			name:    "week shows a collage and the outfit name",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, OutfitDay: &worn},
			want:    []string{"w-12 shrink-0 relative block aspect-square", "Cold Morning Walk"},
			missing: []string{"h-16 w-16", "<li class=\"truncate\">Oat Knit</li>"},
		},
		{
			name:    "week is a horizontal agenda row",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, OutfitDay: &worn},
			want:    []string{"flex-row", "Cold Morning Walk", "w-12 shrink-0 relative block aspect-square"},
			missing: []string{"md:flex-col", "md:min-h-40", "min-h-32", "h-16 w-16"},
		},
		{
			name:     "planned week day renders its forecast once",
			in:       pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, OutfitDay: &planned},
			want:     []string{"Planned"},
			wantOnce: []string{`id="forecast-2026-12-01"`, `id="peek-forecast-2026-12-01"`},
		},
		{
			name: "empty past week day says nothing was logged",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true},
			want: []string{"Nothing logged"},
		},
		{
			name:    "empty future week day invites planning",
			in:      pages.DayCellInput{Day: today.AddDate(0, 0, 2), Today: today, InMonth: true, Week: true},
			want:    []string{"Plan"},
			missing: []string{"Nothing planned"},
		},
		{
			name:    "day photo replaces thumbnails and carries the name chip",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &photo},
			want:    []string{`src="/images/day.png?w=480"`, "bg-card text-text", "Cold Morning Walk"},
			missing: []string{"grid w-full grid-cols-2"},
		},
		{
			name:      "mobile month uses the day photo as cover",
			in:        pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &photo},
			wantMatch: []string{`md:hidden"><img src="/images/day.png\?w=480"`},
		},
		{
			name:      "mobile month falls back to a photo fan",
			in:        pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &worn},
			wantMatch: []string{`md:hidden"><span class="[^"]*\baspect-square\b[^"]*"[^>]*><img src="/images/knit.png\?w=480"`},
		},
		{
			name:      "mobile month without images shows the category emoji",
			in:        pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &bare},
			wantMatch: []string{`md:hidden"><span[^>]*>` + components.CategoryEmoji("Tops") + `</span>`},
		},
		{
			name:      "desktop preview hides on mobile",
			in:        pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &worn},
			wantMatch: []string{`hidden w-full md:block"><span class="[^"]*line-clamp-2[^"]*">Cold Morning Walk</span>\s*<span class="mt-1 w-full relative block aspect-square`},
		},
		{
			name: "swapped chip is a dot on mobile",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &swapped},
			wantMatch: []string{
				`<span role="img" aria-label="Swapped" class="[^"]*\brounded-full\b[^"]*\bsm:hidden\b[^"]*"></span>`,
				`<span class="[^"]*\bhidden\b[^"]*\bsm:inline-flex\b[^"]*">swapped</span>`,
			},
		},
		{
			name:    "week row has room for the swapped chip",
			in:      pages.DayCellInput{Day: day, Today: today, InMonth: true, Week: true, OutfitDay: &swapped},
			want:    []string{`inline-flex items-center rounded-full border-2 px-1.5 font-semibold">swapped</span>`},
			missing: []string{`aria-label="Swapped"`},
		},
		{
			name:     "planned forecast renders once",
			in:       pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &planned},
			wantOnce: []string{`id="forecast-2026-12-01"`, `id="peek-forecast-2026-12-01"`},
		},
		{
			name:      "popover is desktop only",
			in:        pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &worn},
			wantMatch: []string{`role="tooltip" class="[^"]*\bhidden\b[^"]*\bmd:block\b`},
		},
		{
			name: "popover lists every item and links to the outfit",
			in:   pages.DayCellInput{Day: day, Today: today, InMonth: true, OutfitDay: &worn},
			want: []string{
				`role="tooltip"`, "x-cloak", `x-show="peek"`,
				fmt.Sprintf(`href="/outfits/%s"`, outfitID),
				">Dark Jeans</p>", ">Desert Boots</p>",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.DayCell(tt.in).Render(t.Context(), &buf))
			html := buf.String()
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			for _, re := range tt.wantMatch {
				assert.Regexp(t, re, html)
			}
			for _, s := range tt.wantOnce {
				assert.Equal(t, 1, strings.Count(html, s), s)
			}
		})
	}
}

func render(t *testing.T, c templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, c.Render(t.Context(), &buf))
	return buf.String()
}
