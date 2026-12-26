package components_test

import (
	"bytes"
	"strings"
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

func TestUnitSearchResultsJumpGroups(t *testing.T) {
	t.Parallel()

	repairs := components.Jump{Href: "/repairs", Icon: "repairs", Label: "Repairs", Blurb: "Clothes at the tailor or cobbler"}
	logRepair := components.Jump{Href: "/repairs", Icon: "add", Label: "Log a repair"}
	item := components.SearchHit[service.Item]{Value: service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown Work Boots"}}

	tests := []struct {
		name    string
		data    components.SearchResultsData
		want    []string
		missing []string
	}{
		{
			name: "go to and do sit above items in arrow order",
			data: components.SearchResultsData{
				Query:   "rep",
				Pages:   []components.Jump{repairs},
				Actions: []components.Jump{logRepair},
				Items:   []components.SearchHit[service.Item]{item},
			},
			want: []string{
				">Go to</p>",
				`href="/repairs" id="search-result-0"`,
				"Clothes at the tailor or cobbler",
				">Do</p>",
				`href="/repairs" id="search-result-1"`,
				"Log a repair",
				">Items</p>",
				`id="search-result-2"`,
				"Brown Work Boots",
				"/search/looks-like?q=rep&amp;offset=3",
			},
			missing: []string{"Nothing matches"},
		},
		{
			name:    "only pages match",
			data:    components.SearchResultsData{Query: "rep", Pages: []components.Jump{repairs}},
			want:    []string{">Go to</p>", `id="search-result-0"`},
			missing: []string{"Nothing matches", ">Do</p>", ">Items</p>"},
		},
		{
			name:    "nothing matches",
			data:    components.SearchResultsData{Query: "zzz"},
			want:    []string{"Nothing matches"},
			missing: []string{">Go to</p>", ">Do</p>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.SearchResults(tt.data).Render(components.WithVisualSearch(t.Context()), &buf))
			html := buf.String()

			last := -1
			for _, w := range tt.want {
				at := strings.Index(html, w)
				require.GreaterOrEqual(t, at, 0, "missing %q", w)
				assert.Greater(t, at, last, "%q out of order", w)
				last = at
			}
			for _, m := range tt.missing {
				assert.NotContains(t, html, m)
			}
		})
	}
}
