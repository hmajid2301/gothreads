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

func TestUnitEditItemActionsWrap(t *testing.T) {
	t.Parallel()

	html := render(t, pages.EditItem(pages.EditItemInput{Item: service.Item{Name: "Tee", Category: "Tops"}}))
	assert.Contains(t, html, `<div class="mt-6 flex flex-wrap gap-3">`)
	assert.Regexp(t, `<div class="col-span-2 sm:col-span-1"><label for="price"`, html)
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
			missing:  []string{"Update Item"},
			wantBack: true,
		},
		{
			name:     "with return_to but no outfit name",
			input:    pages.EditItemInput{Item: item, ReturnTo: returnTo},
			want:     []string{"↩ Editing for an outfit", fmt.Sprintf(`<input type="hidden" name="return_to" value="%s">`, returnTo), "Save &amp; back to outfit"},
			missing:  []string{"Editing for outfit", "Update Item"},
			wantBack: true,
		},
		{
			name:    "without return_to",
			input:   pages.EditItemInput{Item: item},
			want:    []string{"Update Item"},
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
