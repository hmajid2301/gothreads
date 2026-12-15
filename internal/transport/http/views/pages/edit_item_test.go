package pages_test

import (
	"testing"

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

	html := render(t, pages.EditItem(service.Item{Name: "Tee", Category: "Tops"}, false, nil))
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

			html := render(t, pages.EditItem(tt.item, false, nil))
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

	html := render(t, pages.EditItem(service.Item{Name: "Tee"}, true, nil))
	assert.Contains(t, html, "bg-accent text-ink")
	assert.NotContains(t, html, "text-accent")
}
