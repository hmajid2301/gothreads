package pages_test

import (
	"bytes"
	"testing"
	"time"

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
	acquired := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)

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
			name: "care and acquired shown when set",
			page: pages.ItemDetail(service.Item{ID: itemID, Name: "Tee", WashingDetails: "Hand wash only", AcquiredOn: &acquired}),
			want: []string{"Acquired", "Mar 2024", "Care", "Hand wash only", "whitespace-pre-line"},
		},
		{
			name:    "care and acquired hidden when empty",
			page:    pages.ItemDetail(active),
			missing: []string{"Acquired", `aria-label="Care"`},
		},
		{
			name: "edit form prefills care and acquired",
			page: pages.EditItem(service.Item{ID: itemID, Name: "Tee", WashingDetails: "Hand wash only", AcquiredOn: &acquired}, false, nil),
			want: []string{`name="acquired_on"`, `value="2024-03-15"`, `name="washing_details"`, "Hand wash only"},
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
