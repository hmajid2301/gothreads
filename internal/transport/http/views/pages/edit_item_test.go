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
