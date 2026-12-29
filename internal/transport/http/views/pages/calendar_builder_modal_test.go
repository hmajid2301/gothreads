package pages_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitBuilderModal(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		plan    pages.BuilderPlan
		want    []string
		missing []string
	}{
		{
			name: "from the week board",
			plan: pages.BuilderPlan{Day: day, Modal: true, Week: true},
			want: []string{
				`id="outfit-planned-on" name="planned_on" value="2026-12-30"`, `name="calendar_view" value="week"`,
				`aria-label="Back to calendar"`, `@click.prevent="$dispatch('builder-modal-close')"`,
				`id="builder-picker"`, `id="outfit-suggestion-context"`,
			},
			missing: []string{"<html", "<!doctype"},
		},
		{
			name:    "from the month grid",
			plan:    pages.BuilderPlan{Day: day, Modal: true},
			want:    []string{`name="calendar_view" value="month"`},
			missing: []string{`value="week"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilderModal(pages.OutfitBuilderInput{Plan: &tt.plan}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitBuilderPageKeepsCalendarLink(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)

	html := render(t, pages.OutfitBuilder(pages.OutfitBuilderInput{Plan: &pages.BuilderPlan{Day: day}}))

	assert.Contains(t, html, `href="/calendar?month=2026-12"`)
	assert.NotContains(t, html, "builder-modal-close")
	assert.NotContains(t, html, `name="calendar_view"`)
}

func TestUnitCalendarBuilderModal(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	future := today.AddDate(0, 0, 3)

	tests := []struct {
		name    string
		html    func(t *testing.T) string
		want    []string
		missing []string
	}{
		{
			name: "the week page hosts the modal and rings a saved day",
			html: func(t *testing.T) string {
				return render(t, pages.Calendar(pages.CalendarView{Anchor: today, Today: today, Selected: today, Week: true, Grid: pages.WeekGrid(today)}))
			},
			want: []string{
				`id="builder-modal-body"`, `@builder-modal-saved.window="saved($event.detail.day)"`, `@builder-modal-close.window="close()"`,
				`aria-label="New outfit"`, "savedDay: &#34;&#34;",
				`savedDay === &#34;2026-12-10&#34;`,
			},
		},
		{
			name: "the month grid refreshes after a build",
			html: func(t *testing.T) string {
				month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
				return render(t, pages.Calendar(pages.CalendarView{Anchor: month, Today: today, Selected: today, Grid: pages.MonthGrid(month)}))
			},
			want: []string{`hx-trigger="calendar-days-filled from:body, calendar-outfit-built from:body"`, `id="builder-modal-body"`, `savedDay === &#34;2026-12-10&#34;`},
		},
		{
			name: "a free week day opens the builder in the modal",
			html: func(t *testing.T) string {
				return render(t, pages.DayPane(pages.DayPaneInput{Day: future, Cutoff: today, Week: true}))
			},
			want: []string{
				`href="/outfits/new?date=2026-12-13"`, `hx-get="/outfits/new?date=2026-12-13&amp;modal=1&amp;view=week"`,
				`hx-target="#builder-modal-body"`, `hx-swap="innerHTML settle:0ms"`,
			},
		},
		{
			name: "build new on a planned month day opens the modal too",
			html: func(t *testing.T) string {
				return render(t, pages.DayPane(pages.DayPaneInput{Day: future, Cutoff: today, Entries: plannedFrom(future, 1)}))
			},
			want:    []string{"＋ Build new", `hx-get="/outfits/new?date=2026-12-13&amp;modal=1"`, `hx-target="#builder-modal-body"`},
			missing: []string{"view=week"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := tt.html(t)

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
