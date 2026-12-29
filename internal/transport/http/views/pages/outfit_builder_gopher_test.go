package pages_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitBuilderGopherInitialPreview(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000001"), Name: "White Crew Tee", Category: "Tops"}
	outfit := service.Outfit{Items: []service.Item{tee}}
	for _, tt := range []struct {
		name  string
		input pages.OutfitBuilderInput
		label string
	}{
		{name: "empty", label: "Gopher holding an empty hanger"},
		{name: "preselected", input: pages.OutfitBuilderInput{Preselected: []service.Item{tee}}, label: "Gopher wearing White Crew Tee"},
		{name: "draft", input: pages.OutfitBuilderInput{Outfit: &outfit, Draft: true}, label: "Gopher wearing White Crew Tee"},
		{name: "edit", input: pages.OutfitBuilderInput{Outfit: &outfit}, label: "Gopher wearing White Crew Tee"},
		{name: "trip keeps its layout", input: pages.OutfitBuilderInput{Trip: &pages.BuilderTrip{}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := render(t, pages.OutfitBuilder(tt.input))

			if tt.label == "" {
				assert.NotContains(t, body, `id="builder-gopher"`)
				assert.NotContains(t, body, `id="builder-reuse-notice"`)
				return
			}
			for _, want := range []string{`id="builder-gopher"`, fmt.Sprintf(`aria-label="%s"`, tt.label), `viewBox="16 20 262 236"`, `hx-get="/outfits/new/gopher"`, `hx-sync="this:replace"`, `hx-target="this"`, `hx-include="#builder-gopher-items"`, `hx-trigger="builder-selection-changed from:body"`, `form="builder-gopher-query"`, `:value="gopherIds()"`, `$watch('gopherIds()'`} {
				assert.Contains(t, body, want)
			}
			assert.Contains(t, body, `id="builder-reuse-notice"`)
			assert.NotContains(t, body, `motion-safe:animate-gopher-pop`)
		})
	}
}
