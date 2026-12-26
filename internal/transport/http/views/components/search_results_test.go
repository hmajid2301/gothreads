package components_test

import (
	"bytes"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitSearchResultsHighlight(t *testing.T) {
	t.Parallel()

	item := func(name string) components.SearchHit[service.Item] {
		return components.SearchHit[service.Item]{Value: service.Item{ID: uuid.Must(uuid.NewV7()), Name: name}}
	}

	tests := []struct {
		name string
		data components.SearchResultsData
		want []string
	}{
		{
			name: "first row starts selected",
			data: components.SearchResultsData{Query: "tee", Items: []components.SearchHit[service.Item]{item("White Tee"), item("Grey Tee")}},
			want: []string{
				`id="search-result-0" role="option" aria-selected="true" :aria-selected="(active === 0).toString()"`,
				`id="search-result-1" role="option" aria-selected="false" :aria-selected="(active === 1).toString()"`,
				"aria-selected:bg-surface aria-selected:border-border",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.SearchResults(tt.data).Render(t.Context(), &buf))
			html := buf.String()

			assert.NotContains(t, html, ":class", "rows highlight from aria-selected so a Back snapshot cannot keep two lit")
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
		})
	}
}
