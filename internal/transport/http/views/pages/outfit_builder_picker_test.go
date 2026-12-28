package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitBuilderPicker(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops", ImageURL: "/images/tee.png"}
	oxford := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3, LastWorn: time.Now()}}
	repair := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Torn Tee", Category: "Tops", AtRepair: true}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Jeans", Category: "Bottoms", ColorSwatch: "Navy"}
	collection := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		view    pages.BuilderPickerView
		want    []string
		notWant []string
	}{
		{
			name: "items pick through the builder",
			view: pages.BuilderPickerView{Slot: "Tops", Items: []service.Item{tee, oxford, repair}},
			want: []string{
				`data-picker-slot="Tops"`, `id="builder-picker-title"`, "Choose a top",
				`placeholder="Search tops by name, brand or colour"`,
				`@click="pickFromPicker($el.dataset)"`,
				fmt.Sprintf(`data-id="%s"`, tee.ID), `data-category="Tops"`, `data-outdoor="false"`,
				`aria-pressed="false" aria-label="White Tee"`,
				"wash me!", "data-builder-at-repair",
				`@click="startAdd(picker.slot); closePicker()"`, "New from link or photo",
				"Suggest one", `@click="suggestOne(); closePicker()"`,
				`hx-select="#builder-picker-results"`, `form="builder-picker-query"`,
				">Done<",
				fmt.Sprintf(`id="builder-picker-item-%s"`, tee.ID),
				`<p role="status" class="sr-only">3 tops</p>`,
			},
			notWant: []string{"✨ Suggest one", `hx-post="/outfits/suggest"`, "Goes with", "Not worn lately", `role="group" aria-label="Filter pieces"`},
		},
		{
			name: "selected pieces are greyed and marked",
			view: pages.BuilderPickerView{Slot: "Tops", Items: []service.Item{tee}, Selected: []uuid.UUID{tee.ID}},
			want: []string{`aria-pressed="true" aria-label="White Tee (in this outfit)"`, "In outfit", "group-aria-pressed:opacity-40"},
		},
		{
			name: "chips toggle through server URLs",
			view: pages.BuilderPickerView{
				Slot: "Tops", Items: []service.Item{oxford}, Selected: []uuid.UUID{jeans.ID}, GoesWith: &jeans, GoesOn: true,
				NotWorn: map[uuid.UUID]service.NotWornItem{oxford.ID: {Item: oxford, Days: 42}}, NotWornOn: true,
				Formalities: []string{"casual", "smart"}, Formality: "smart", Collection: collection,
			},
			want: []string{
				"Goes with Dark Jeans", "Not worn lately", "42 days", ">Casual", ">Smart",
				fmt.Sprintf(`hx-get="/outfits/new/picker?collection=%s&amp;formality=smart&amp;notworn=1&amp;slot=Tops"`, collection),
				fmt.Sprintf(`hx-get="/outfits/new/picker?collection=%s&amp;formality=smart&amp;goes=1&amp;slot=Tops"`, collection),
				fmt.Sprintf(`hx-get="/outfits/new/picker?collection=%s&amp;formality=casual&amp;goes=1&amp;notworn=1&amp;slot=Tops"`, collection),
				fmt.Sprintf(`hx-get="/outfits/new/picker?collection=%s&amp;goes=1&amp;notworn=1&amp;slot=Tops"`, collection),
				`hx-include="#builder-picker-q"`, `aria-pressed="true"`,
				`id="builder-picker-goes"`, `id="builder-picker-notworn"`, `id="builder-picker-formality-smart"`,
				`:hx-vals="pickerSelectedVals()"`, `hx-sync="#builder-picker-loader:replace"`,
				fmt.Sprintf(`hx-get="/outfits/new/picker?collection=%s&amp;formality=smart&amp;goes=1&amp;notworn=1&amp;slot=Tops" hx-trigger="builder-picker-refresh from:body"`, collection),
			},
			notWant: []string{"selected="},
		},
		{
			name: "collection-only filter rides along in chip links",
			view: pages.BuilderPickerView{Slot: "Tops", Items: []service.Item{oxford}, Collection: collection, Only: true, NotWorn: map[uuid.UUID]service.NotWornItem{oxford.ID: {Item: oxford, Never: true}}},
			want: []string{fmt.Sprintf(`hx-get="/outfits/new/picker?collection=%s&amp;notworn=1&amp;only=1&amp;slot=Tops"`, collection)},
		},
		{
			name: "empty wardrobe slot",
			view: pages.BuilderPickerView{Slot: "Shoes"},
			want: []string{"Choose shoes", "No shoes in your wardrobe yet."},
		},
		{
			name: "empty after filtering",
			view: pages.BuilderPickerView{Slot: "Shoes", Query: "suede"},
			want: []string{"No shoes match those filters.", `value="suede"`},
		},
		{
			name: "layer mode",
			view: pages.BuilderPickerView{Slot: "Tops", Layer: true},
			want: []string{"Layer another top", "layer=1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.BuilderPicker(tt.view))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}
