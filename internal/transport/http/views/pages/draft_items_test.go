package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitDraftBadge(t *testing.T) {
	t.Parallel()

	html := render(t, components.DraftBadge())
	assert.Contains(t, html, ">Draft<")
	assert.Contains(t, html, "bg-highlight text-ink")
}

func TestUnitBuilderShowsUncategorisedSelectedItem(t *testing.T) {
	t.Parallel()

	noCategory := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Imported Tee", IsDraft: true}
	tests := []struct {
		name  string
		items []service.Item
		want  []string
	}{
		{name: "only uncategorised", items: []service.Item{noCategory}, want: []string{`<section data-row=""`, `rowItems(&#39;&#39;)`, ">Other</h2>"}},
		{name: "mixed", items: []service.Item{noCategory, {Name: "Tee", Category: "Tops"}}, want: []string{`<section data-row=""`, `<section data-row="Tops"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(inTrip(pages.OutfitBuilderInput{Items: tt.items})))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			assert.NotContains(t, html, "Add clothes to your wardrobe")
		})
	}

	html := render(t, pages.OutfitBuilder(inTrip(pages.OutfitBuilderInput{Items: []service.Item{{Name: "Tee", Category: "Tops"}}})))
	_, other, _ := strings.Cut(html, `<section data-row=""`)
	other, _, _ = strings.Cut(other, ">")
	assert.Contains(t, other, `x-show="rowItems(&#39;&#39;).length || open === &#39;&#39; || rowHasPending(&#39;&#39;)" x-cloak`)
}

func TestUnitDraftItemPages(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	draft := service.Item{ID: id, Name: "Imported Tee", Category: "Tops", IsDraft: true}
	done := service.Item{ID: id, Name: "Imported Tee", Category: "Tops"}
	noCategory := service.Item{ID: id, Name: "Imported Tee", IsDraft: true}

	tests := []struct {
		name    string
		page    func(item service.Item) templ.Component
		item    service.Item
		want    []string
		missing []string
	}{
		{name: "detail draft", page: func(i service.Item) templ.Component { return pages.ItemDetail(i, nil) }, item: draft, want: []string{">Draft<"}},
		{name: "detail done", page: func(i service.Item) templ.Component { return pages.ItemDetail(i, nil) }, item: done, missing: []string{">Draft<"}},
		{
			name: "builder draft",
			page: func(i service.Item) templ.Component {
				return pages.BuilderPicker(pages.BuilderPickerView{Slot: service.BuilderSlot(i), Items: []service.Item{i}})
			},
			item: draft, want: []string{">Draft<"},
		},
		{
			name: "builder done",
			page: func(i service.Item) templ.Component {
				return pages.BuilderPicker(pages.BuilderPickerView{Slot: service.BuilderSlot(i), Items: []service.Item{i}})
			},
			item: done, missing: []string{">Draft<"},
		},
		{
			name: "builder without category",
			page: func(i service.Item) templ.Component {
				return pages.BuilderPicker(pages.BuilderPickerView{Slot: service.BuilderSlot(i), Items: []service.Item{i}})
			},
			item: noCategory, want: []string{"Imported Tee"},
		},
		{
			name: "outfit detail draft",
			page: func(i service.Item) templ.Component {
				return pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{Name: "Fit", Items: []service.Item{i}}, Today: time.Time{}})
			},
			item: draft, want: []string{">Draft<"},
		},
		{
			name: "outfit detail done",
			page: func(i service.Item) templ.Component {
				return pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{Name: "Fit", Items: []service.Item{i}}, Today: time.Time{}})
			},
			item: done, missing: []string{">Draft<"},
		},
		{
			name: "outfit detail without category has no chip",
			page: func(i service.Item) templ.Component {
				return pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{Name: "Fit", Items: []service.Item{i}}, Today: time.Time{}})
			},
			item: noCategory, want: []string{"Imported Tee"}, missing: []string{"text-foreground\"></span>"},
		},
		{
			name: "calendar peek draft",
			page: func(i service.Item) templ.Component {
				return pages.Calendar(pages.CalendarView{
					Anchor: day, Today: day, Grid: pages.MonthGrid(day),
					Days: []service.OutfitDay{{Day: day, OutfitID: id, OutfitName: "Work", Status: service.OutfitDayWorn, Items: []service.Item{i}}},
				})
			},
			item: draft, want: []string{">Draft<"},
		},
		{name: "edit draft banner", page: func(i service.Item) templ.Component { return pages.EditItem(pages.EditItemInput{Item: i}) }, item: draft, want: []string{
			"This item was imported and hasn't been checked yet", "Mark as done", `hx-post="/items/` + id.String() + `/publish"`,
		}},
		{name: "edit done has no banner", page: func(i service.Item) templ.Component { return pages.EditItem(pages.EditItemInput{Item: i}) }, item: done, missing: []string{"Mark as done", "been checked yet"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page(tt.item))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
