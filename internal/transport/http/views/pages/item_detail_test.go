package pages_test

import (
	"bytes"
	"testing"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitArchivedItemRendering(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	active := service.Item{ID: itemID, Name: "Tee", Category: "Tops"}
	archived := service.Item{ID: itemID, Name: "Tee", Category: "Tops", Archived: true}

	tests := []struct {
		name    string
		page    templ.Component
		want    []string
		missing []string
	}{
		{
			name:    "active item offers archive",
			page:    pages.ItemDetail(active),
			want:    []string{`hx-post="/items/` + itemID.String() + `/archive"`},
			missing: []string{"/unarchive", ">Archived<"},
		},
		{
			name:    "archived item offers unarchive and shows chip",
			page:    pages.ItemDetail(archived),
			want:    []string{`hx-post="/items/` + itemID.String() + `/unarchive"`, "Archived"},
			missing: []string{`/archive"`},
		},
		{
			name:    "outfit dims archived item",
			page:    pages.OutfitDetail(service.Outfit{Name: "Fit", Items: []service.Item{archived}}),
			want:    []string{"opacity-50", "Archived"},
		},
		{
			name:    "outfit shows active item normally",
			page:    pages.OutfitDetail(service.Outfit{Name: "Fit", Items: []service.Item{active}}),
			missing: []string{"opacity-50", "Archived"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tt.page.Render(t.Context(), &buf))
			html := buf.String()
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
