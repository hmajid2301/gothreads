package pages_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/layouts"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitArchivedItemRendering(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	active := service.Item{ID: itemID, Name: "Tee", Category: "Tops"}
	archived := service.Item{ID: itemID, Name: "Tee", Category: "Tops", Archived: true}
	acquired := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	outdoor := true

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
			name: "gallery shows extra photos with owner controls",
			page: pages.ItemDetail(service.Item{ID: itemID, Name: "Tee", ImageURL: "/images/front.png", Photos: []service.ItemPhoto{{ID: photoID, ImageURL: "/images/back.png"}}}),
			want: []string{`id="item-gallery"`, `src="/images/back.png?w=480"`, `src="/images/front.png" :src`, "1 / 2", `/photos/` + photoID.String() + `/cover"`, `hx-delete="/items/` + itemID.String() + `/photos/` + photoID.String() + `"`, `hx-post="/items/` + itemID.String() + `/photos"`},
		},
		{
			name:    "shared gallery is read-only",
			page:    pages.SharedItemDetail(layouts.ShareView{Token: "tok"}, service.Item{ID: itemID, Name: "Tee", ImageURL: "/images/front.png", Photos: []service.ItemPhoto{{ID: photoID, ImageURL: "/images/back.png"}}}),
			want:    []string{`src="/images/back.png?w=480"`, "1 / 2"},
			missing: []string{"/cover\"", "hx-delete", `/photos"`},
		},
		{
			name:    "never-wash item hides laundry count and mark washed",
			page:    pages.ItemDetail(service.Item{ID: itemID, Name: "Belt", Laundry: service.Laundry{WearsSinceWash: 4, Threshold: 0}}),
			want:    []string{"No wash needed"},
			missing: []string{"Mark washed", "4/0", "Laundry time"},
		},
		{
			name: "washable item shows count and mark washed",
			page: pages.ItemDetail(service.Item{ID: itemID, Name: "Tee", Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 5}}),
			want: []string{"2/5 wears", "Mark washed"},
		},
		{
			name:    "empty care still offers ai to the owner",
			page:    pages.ItemDetail(active),
			want:    []string{`aria-label="Care"`, "Ask AI for care tips"},
			missing: []string{"Acquired", "General care for"},
		},
		{
			name:    "shared page hides empty care",
			page:    pages.SharedItemDetail(layouts.ShareView{Token: "tok", OwnerName: "Ann"}, active),
			missing: []string{`aria-label="Care"`, "Ask AI for care tips"},
		},
		{
			name:    "shared page shows care without the ai button",
			page:    pages.SharedItemDetail(layouts.ShareView{Token: "tok", OwnerName: "Ann"}, service.Item{ID: itemID, Name: "Shoe", Materials: []service.Material{{Name: "Suede"}}, CareAI: "Brush when dry"}),
			want:    []string{`aria-label="Care"`, "General care for suede", "<li>Brush when dry</li>"},
			missing: []string{"Ask AI for care tips", "Refresh AI tips", "/care"},
		},
		{
			name: "edit form prefills care and acquired",
			page: pages.EditItem(service.Item{ID: itemID, Name: "Tee", WashingDetails: "Hand wash only", AcquiredOn: &acquired}, false, nil),
			want: []string{`name="acquired_on"`, `value="2024-03-15"`, `name="washing_details"`, "Hand wash only"},
		},
		{
			name:    "edit form follows the outdoor rule",
			page:    pages.EditItem(service.Item{ID: itemID, Name: "Scarf", Category: "Accessories", AccessoryType: "Scarf"}, false, nil),
			want:    []string{`name="outdoor_layer"`, "Outdoor layer — taken off indoors", `outdoorMode: &#39;default&#39;`, `outdoor: true`, `x-model="accessoryType"`, "Reset to default"},
		},
		{
			name: "edit form shows an override",
			page: pages.EditItem(service.Item{ID: itemID, Name: "Parka", Category: "Outerwear", OutdoorLayer: &outdoor}, false, nil),
			want: []string{`outdoorMode: &#39;override&#39;`, `outdoor: true`},
		},
		{
			name: "detail shows outdoor layer",
			page: pages.ItemDetail(service.Item{ID: itemID, Name: "Parka", Category: "Outerwear", OutdoorLayer: &outdoor}),
			want: []string{"Outdoor layer</p>"},
		},
		{
			name:    "detail hides outdoor layer for indoor items",
			page:    pages.ItemDetail(service.Item{ID: itemID, Name: "Watch", Category: "Accessories", AccessoryType: "Watch"}),
			missing: []string{"Outdoor layer</p>"},
		},
		{
			name:    "outfit dims archived item",
			page:    pages.OutfitDetail(service.Outfit{Name: "Fit", Items: []service.Item{archived}}, time.Time{}),
			want:    []string{"hover:-translate-y-0.5 opacity-50", "Archived"},
		},
		{
			name:    "outfit shows active item normally",
			page:    pages.OutfitDetail(service.Outfit{Name: "Fit", Items: []service.Item{active}}, time.Time{}),
			missing: []string{"hover:-translate-y-0.5 opacity-50", "Archived"},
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

func TestUnitItemDetailActions(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	laundry := service.Laundry{WearsSinceWash: 2, Threshold: 5}

	tests := []struct {
		name    string
		item    service.Item
		want    []string
		missing []string
	}{
		{
			name: "active item keeps wear and edit up front and the rest in a menu",
			item: service.Item{ID: itemID, Name: "Tee", Category: "Tops", Laundry: laundry},
			want: []string{
				"Wear It Today", `href="/items/` + itemID.String() + `/edit"`,
				`aria-label="More actions"`, `aria-haspopup="menu"`, `role="menu"`, `@click.outside="open = false"`, `@keydown.escape="open = false"`,
				`role="menuitem" hx-post="/items/` + itemID.String() + `/clone"`,
				`role="menuitem" hx-post="/items/` + itemID.String() + `/archive"`,
				`role="menuitem" hx-delete="/items/` + itemID.String() + `"`,
				`hx-confirm="Delete this item?"`, `hx-confirm="Archive this item?`,
			},
			missing: []string{"/unarchive"},
		},
		{
			name:    "archived item offers unarchive in the menu",
			item:    service.Item{ID: itemID, Name: "Tee", Category: "Tops", Archived: true, Laundry: laundry},
			want:    []string{`role="menuitem" hx-post="/items/` + itemID.String() + `/unarchive"`},
			missing: []string{`/archive"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetail(tt.item))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}

			worn := html[strings.Index(html, ">Worn<"):]
			worn = worn[:strings.Index(worn, ">Size<")]
			assert.Contains(t, worn, `id="wear-count"`)
			assert.Contains(t, worn, `id="laundry-status"`, "laundry sits inside the worn tile")
			assert.Equal(t, 1, strings.Count(html, `id="laundry-status"`))
		})
	}
}
