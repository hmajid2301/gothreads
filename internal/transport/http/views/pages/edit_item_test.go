package pages_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitCareFieldMarkerRequiresInitialization(t *testing.T) {
	t.Parallel()
	html := render(t, pages.CareField(pages.CareFieldInput{}))
	assert.Contains(t, html, `<template x-if="true"><input type="hidden" name="care_present" value="1"></template>`)
}

func TestUnitMaterialsFieldFitsPhones(t *testing.T) {
	t.Parallel()

	html := render(t, pages.MaterialsField(nil))

	tests := []struct {
		name string
		want string
	}{
		{name: "fieldset can shrink inside the form grid", want: `class="flex min-w-0 flex-col gap-2"`},
		{name: "percent box narrows on phones", want: `w-16 rounded-xl border-2 px-3 py-2.5 text-sm focus:ring-3 focus:outline-none sm:w-20`},
		{name: "part box narrows on phones", want: `w-24 rounded-xl border-2 px-3 py-2.5 text-sm focus:ring-3 focus:outline-none sm:w-28`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, html, tt.want)
		})
	}
}

func TestUnitEditItemBasics(t *testing.T) {
	t.Parallel()

	item := service.Item{
		ID:       uuid.Must(uuid.NewV7()),
		Name:     "Rust Bomber Jacket",
		Category: "Outerwear",
		Brand:    "Arket",
		Color:    "Rust",
		Seasons:  []string{"spring", "autumn"},
	}
	html := render(t, pages.EditItem(pages.EditItemInput{Item: item}))

	tests := []struct {
		name string
		want []string
	}{
		{
			name: "basics group is always visible",
			want: []string{
				">Basics<", `id="name"`, `value="Rust Bomber Jacket"`,
				`for="brand"`, `value="Arket"`, `for="color"`, `>Colour<`, `value="Rust"`,
				`name="seasons"`, `value="spring" checked`, `value="autumn" checked`,
			},
		},
		{
			name: "type chips list every category once",
			want: []string{`name="category"`, `x-model="category"`, `@change="$dispatch('category-changed', $el.value)"`, `has-checked:bg-primary`, `has-checked:text-ink`},
		},
	}

	assert.Equal(t, len(service.ItemCategories), strings.Count(html, `name="category"`))
	for _, cat := range service.ItemCategories {
		assert.Contains(t, html, fmt.Sprintf(`value="%s"`, cat))
	}
	assert.Regexp(t, `<input[^>]*value="Outerwear"[^>]*checked`, html)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
		})
	}
}

func TestUnitEditItemPhotoSwapsOutOfBandOnlyInReplaceResponse(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber Jacket", ImageURL: "/images/items/rust.png"}

	tests := []struct {
		name    string
		html    string
		wantOOB bool
	}{
		{name: "full edit page", html: render(t, pages.EditItem(pages.EditItemInput{Item: item})), wantOOB: false},
		{name: "replace photo response", html: render(t, pages.ItemPhoto(item, true)), wantOOB: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, tt.html, `id="item-photo"`)
			assert.Contains(t, tt.html, `src="/images/items/rust.png"`)
			assert.Equal(t, tt.wantOOB, strings.Contains(tt.html, `id="item-photo" hx-swap-oob="true"`))
		})
	}
}

func TestUnitEditItemGroups(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	percent := 100
	outdoor := true

	tests := []struct {
		name string
		item service.Item
		want []string
	}{
		{
			name: "empty fields summarise with placeholders",
			item: service.Item{
				ID:       id,
				Name:     "Tee",
				Category: "Tops",
				Price:    &service.Money{Minor: 12000, Currency: "GBP"},
				Laundry:  service.Laundry{Threshold: 5},
			},
			want: []string{
				"Size, price &amp; shop link", "£120 · no size",
				"Materials &amp; care", "empty · ✨ fill with AI",
				"Laundry &amp; layering", "wash every 5 wears · not an outdoor layer",
			},
		},
		{
			name: "filled fields show their current values",
			item: service.Item{
				ID:           id,
				Name:         "Jacket",
				Category:     "Outerwear",
				Size:         service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}},
				Materials:    []service.Material{{Name: "Cotton", Percent: &percent}},
				Laundry:      service.Laundry{Threshold: 7},
				OutdoorLayer: &outdoor,
			},
			want: []string{
				"no price · M",
				"100% Cotton · ✨ fill with AI",
				"wash every 7 wears · outdoor layer",
			},
		},
		{
			name: "never-wash items say so",
			item: service.Item{ID: id, Name: "Boots", Category: "Shoes", Laundry: service.Laundry{Threshold: service.NeverWashThreshold}},
			want: []string{"never washed · not an outdoor layer"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.EditItem(pages.EditItemInput{Item: tt.item}))
			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
		})
	}
}

func TestUnitEditItemGroupsCollapseSecondaryFields(t *testing.T) {
	t.Parallel()

	html := render(t, pages.EditItem(pages.EditItemInput{
		Item: service.Item{
			ID:             uuid.Must(uuid.NewV7()),
			Name:           "Tee",
			Category:       "Tops",
			Description:    "Soft cotton tee",
			WashingDetails: "Machine wash 30°C",
		},
	}))

	assert.Equal(t, 3, strings.Count(html, "<details"))

	basics := strings.SplitN(html, "<details", 2)[0]
	for _, hidden := range []string{`<textarea name="description"`, `name="acquired_on"`, `name="washing_details"`, `name="price"`, `name="source_url"`} {
		assert.NotContains(t, basics, hidden)
		assert.Contains(t, html, hidden)
	}
}

func TestUnitEditItemStickySaveBar(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}
	html := render(t, pages.EditItem(pages.EditItemInput{Item: item}))

	assert.Contains(t, html, "sticky bottom-4")
	assert.Contains(t, html, `type="submit"`)
	assert.Contains(t, html, ">Save<")
	assert.Contains(t, html, fmt.Sprintf(`href="/items/%s"`, item.ID))
	assert.NotContains(t, html, "hx-delete")
	assert.NotContains(t, html, ">Delete<")
}

func TestUnitEditItemDraftNotes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		item    service.Item
		want    []string
		missing []string
	}{
		{
			name:    "imported draft explains where details came from",
			item:    service.Item{Name: "Tee", IsDraft: true, ImageURL: "/images/tee.png"},
			want:    []string{"Details were read from the shop page, and AI filled any gaps."},
			missing: []string{"couldn&#39;t save the shop&#39;s photo"},
		},
		{
			name: "imported draft without a photo asks for one",
			item: service.Item{Name: "Tee", IsDraft: true},
			want: []string{"couldn&#39;t save the shop&#39;s photo"},
		},
		{
			name:    "checked items have no draft note",
			item:    service.Item{Name: "Tee"},
			missing: []string{"Details were read from the shop page"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.EditItem(pages.EditItemInput{Item: tt.item}))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitEditItemAIBadgeUsesInkOnPastel(t *testing.T) {
	t.Parallel()

	html := render(t, pages.EditItem(pages.EditItemInput{Item: service.Item{Name: "Tee"}, AISource: true}))
	assert.Contains(t, html, "bg-accent text-ink")
	assert.NotContains(t, html, "text-accent")
}

func TestUnitEditItemPatternPicker(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Check Suit", Category: "Outerwear", Pattern: "check"}
	html := render(t, pages.EditItem(pages.EditItemInput{Item: item}))

	assert.Contains(t, html, `id="pattern-picker"`)
	assert.Regexp(t, `<input[^>]*name="pattern"[^>]*value="check"[^>]*checked`, html)
	formalityIdx := strings.Index(html, `id="formality-picker"`)
	patternIdx := strings.Index(html, `id="pattern-picker"`)
	assert.True(t, formalityIdx >= 0 && patternIdx > formalityIdx, "pattern picker must render after the formality picker")
}

func TestUnitEditItemPatternAIBadge(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Check Suit", Category: "Outerwear", Pattern: "check"}
	html := render(t, pages.EditItem(pages.EditItemInput{Item: item, AISource: true}))

	assert.Contains(t, html, "AI")
}

func TestUnitEditItemReturnTo(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Veja V-10", Category: "Shoes"}
	returnTo := fmt.Sprintf("/outfits/%s/edit", uuid.Must(uuid.NewV7()))
	backLink := regexp.MustCompile(fmt.Sprintf(`<a href="%s"[^>]*>Back to outfit</a>`, regexp.QuoteMeta(returnTo)))
	returnMarkers := []string{"↩ Editing for outfit", `name="return_to"`, "Back to outfit", "Save &amp; back to outfit"}

	tests := []struct {
		name     string
		input    pages.EditItemInput
		want     []string
		missing  []string
		wantBack bool
	}{
		{
			name:     "with return_to and outfit name",
			input:    pages.EditItemInput{Item: item, ReturnTo: returnTo, ReturnLabel: "Saturday Market Run"},
			want:     []string{"↩ Editing for outfit", "Saturday Market Run", fmt.Sprintf(`<input type="hidden" name="return_to" value="%s">`, returnTo), "Save &amp; back to outfit", "bg-secondary text-ink"},
			missing:  []string{">Save<"},
			wantBack: true,
		},
		{
			name:     "with return_to but no outfit name",
			input:    pages.EditItemInput{Item: item, ReturnTo: returnTo},
			want:     []string{"↩ Editing for an outfit", fmt.Sprintf(`<input type="hidden" name="return_to" value="%s">`, returnTo), "Save &amp; back to outfit"},
			missing:  []string{"Editing for outfit", ">Save<"},
			wantBack: true,
		},
		{
			name:    "without return_to",
			input:   pages.EditItemInput{Item: item},
			want:    []string{">Save<"},
			missing: returnMarkers,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.EditItem(tt.input))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, tt.wantBack, backLink.MatchString(html))
			leave := fmt.Sprintf(`/items/%s"`, item.ID)
			if tt.wantBack {
				assert.NotContains(t, html, `href="`+leave, "arrow and Cancel should go back to the outfit")
				assert.Equal(t, 3, strings.Count(html, fmt.Sprintf(`href="%s"`, returnTo)))
			} else {
				assert.Equal(t, 2, strings.Count(html, `href="`+leave))
			}
		})
	}
}

func TestUnitEditItemSizeField(t *testing.T) {
	t.Parallel()

	item := service.Item{
		ID:       uuid.Must(uuid.NewV7()),
		Name:     "Tee",
		Category: "Tops",
		Size:     service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}},
	}
	html := render(t, pages.EditItem(pages.EditItemInput{Item: item}))

	tests := []struct {
		name string
		want string
	}{
		{name: "system select", want: `id="size_system"`},
		{name: "value select for fixed list", want: `<select name="size_value" id="size_value"`},
		{name: "category options in state", want: `&#34;system&#34;:&#34;letter&#34;`},
		{name: "letter options", want: `[&#34;XXS&#34;,&#34;XS&#34;`},
		{name: "category change event", want: `$dispatch('category-changed', $el.value)`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, html, tt.want)
		})
	}
}

func TestUnitEditItemFormality(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Check Suit", Category: "Outerwear", OuterwearType: "Suit", Formality: "smart"}

	tests := []struct {
		name      string
		input     pages.EditItemInput
		want      []string
		notWant   []string
		wantBadge bool
	}{
		{
			name:  "picker sits under the swatch picker with the saved value",
			input: pages.EditItemInput{Item: item},
			want: []string{
				`id="formality-picker"`, `name="formality" value="smart" checked`, `name="formality" value=""`,
				fmt.Sprintf(`hx-post="/items/%s/formality/suggest"`, item.ID), "Used by outfit counts and filters.",
				`<option value="Suit" selected>Suit</option>`, `x-show="outerwearType === 'Suit'"`, "Counts as your bottoms in outfits",
			},
			notWant: []string{"Suggested by AI"},
		},
		{
			name:      "ai source shows the badge",
			input:     pages.EditItemInput{Item: item, AISource: true},
			wantBadge: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.EditItem(tt.input))
			swatch := strings.Index(html, `id="swatch-picker"`)
			picker := strings.Index(html, `id="formality-picker"`)
			assert.Greater(t, picker, swatch)
			legend, _, _ := strings.Cut(html[picker:], "</legend>")
			assert.Equal(t, tt.wantBadge, strings.Contains(legend, "✨"))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}
