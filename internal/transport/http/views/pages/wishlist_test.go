package pages_test

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitWishlistOverviewSummary(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))
	want := service.Want{ID: id, Name: "Chore jacket", Kind: service.WantStyle, Category: "Outerwear", Notes: "Detail notes only", FitLine: "Historic AI fit", Links: []service.WantLink{{Title: "Listing details only"}}}
	var buf bytes.Buffer
	require.NoError(t, pages.Wishlist(pages.WishlistView{Wants: []service.Want{want}}).Render(t.Context(), &buf))

	for _, text := range []string{`href="/wishlist/new"`, fmt.Sprintf(`href="/wishlist/%s"`, id), "Chore jacket", "Outerwear · 1 link"} {
		require.Contains(t, buf.String(), text)
	}
	for _, text := range []string{"Detail notes only", "Historic AI fit", "Listing details only", "Bought it"} {
		require.NotContains(t, buf.String(), text)
	}
}

func TestUnitWishlistCoverPhoto(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))
	link := uuid.Must(uuid.FromString("edc28361-9543-429b-b782-386b64b6179f"))
	photo := uuid.Must(uuid.FromString("8972c746-a318-4008-9358-7acb3fa76812"))

	for _, tt := range []struct {
		name string
		want service.Want
		path string
	}{
		{"reference wins", service.Want{PhotoIDs: []uuid.UUID{photo}, Links: []service.WantLink{{ID: link, HasPreviewImage: true}}}, fmt.Sprintf("/wishlist/%s/photos/%s", id, photo)},
		{"listing upload", service.Want{Links: []service.WantLink{{ID: link, PhotoIDs: []uuid.UUID{photo}, HasPreviewImage: true}}}, fmt.Sprintf("/wishlist/%s/links/%s/photos/%s", id, link, photo)},
		{"shop preview", service.Want{Links: []service.WantLink{{ID: link, HasPreviewImage: true}}}, fmt.Sprintf("/wishlist/%s/links/%s/image", id, link)},
		{"placeholder", service.Want{}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.ID, tt.want.Kind = id, service.WantStyle
			var buf bytes.Buffer
			require.NoError(t, pages.Wishlist(pages.WishlistView{Wants: []service.Want{tt.want}}).Render(t.Context(), &buf))

			if tt.path == "" {
				require.NotContains(t, buf.String(), fmt.Sprintf(`src="/wishlist/%s`, id))
			} else {
				require.Contains(t, buf.String(), fmt.Sprintf(`src="%s"`, tt.path))
			}
		})
	}
}

func TestUnitWishlistRowStatus(t *testing.T) {
	photo := uuid.Must(uuid.FromString("8972c746-a318-4008-9358-7acb3fa76812"))
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }

	for _, tt := range []struct {
		name string
		want service.Want
		line string
	}{
		{"nothing yet", service.Want{Category: "Bottoms"}, "Bottoms · add a photo or link"},
		{"photo only", service.Want{Category: "Shoes", PhotoIDs: []uuid.UUID{photo}}, "Shoes · add a shop link"},
		{"no category", service.Want{}, "add a photo or link"},
		{"one unpriced link", service.Want{Links: []service.WantLink{{}}}, "1 link"},
		{"one priced link", service.Want{Links: []service.WantLink{{Price: gbp(3990)}}}, "1 link · £39.90"},
		{
			"cheapest of several",
			service.Want{Category: "Outerwear", Links: []service.WantLink{{Price: gbp(9500)}, {}, {Price: gbp(3990)}}},
			"Outerwear · 3 links · from £39.90",
		},
		{
			"mixed currencies",
			service.Want{Links: []service.WantLink{{Price: gbp(3990)}, {Price: &service.Money{Minor: 4500, Currency: "EUR"}}}},
			"2 links",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.ID, tt.want.Kind, tt.want.Name = photo, service.WantStyle, "Navy chinos"
			var buf bytes.Buffer

			require.NoError(t, pages.Wishlist(pages.WishlistView{Wants: []service.Want{tt.want}}).Render(t.Context(), &buf))

			_, row, _ := strings.Cut(buf.String(), `id="wishlist-styles"`)
			line := regexp.MustCompile(`(?s)<p data-want-status[^>]*>(.*?)</p>`).FindStringSubmatch(row)
			require.Len(t, line, 2)
			require.Equal(t, tt.line, strings.Join(strings.Fields(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(line[1], "")), " "))
			require.NotContains(t, row, "listing")
		})
	}
}

func TestUnitWishlistRowTile(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))

	for _, tt := range []struct {
		name       string
		want       service.Want
		emoji, bg  string
	}{
		{"category on swatch", service.Want{Category: "Shoes", Swatch: "Brown"}, "👟", "bg-swatch-soft-brown"},
		{"no swatch", service.Want{Category: "Bottoms"}, "👖", "bg-photo"},
		{"nothing set", service.Want{}, "🧺", "bg-photo"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.ID, tt.want.Kind, tt.want.Name = id, service.WantStyle, "Suede loafers"
			var buf bytes.Buffer

			require.NoError(t, pages.Wishlist(pages.WishlistView{Wants: []service.Want{tt.want}}).Render(t.Context(), &buf))

			tile := regexp.MustCompile(`<span data-want-tile[^>]*class="([^"]*)"[^>]*>([^<]*)</span>`).FindStringSubmatch(buf.String())
			require.Len(t, tile, 3)
			require.Contains(t, strings.Fields(tile[1]), tt.bg)
			require.Equal(t, tt.emoji, strings.TrimSpace(tile[2]))
		})
	}
}

func TestUnitWishlistDetailHidesFit(t *testing.T) {
	want := service.Want{Kind: service.WantProduct, Name: "Boots", FitLine: "Historic AI fit", Size: &service.Size{System: service.SizeUK, Value: "9"}, Links: []service.WantLink{{Brand: "Carhartt", URL: "https://shop.example/boots"}}}
	var buf bytes.Buffer
	require.NoError(t, pages.WishlistCard(pages.WishlistCardInput{Want: want}).Render(t.Context(), &buf))

	for _, text := range []string{"Carhartt", "Planned: UK 9", "Bought it", "Check price"} {
		require.Contains(t, buf.String(), text)
	}
	for _, text := range []string{"Historic AI fit", "How does this fit?", "Working out how this fits"} {
		require.NotContains(t, buf.String(), text)
	}
}

func TestUnitWishlistComparisonLayout(t *testing.T) {
	styleID, linkID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	view := pages.WishlistView{Wants: []service.Want{
		{ID: styleID, Kind: service.WantStyle, Name: "Pleated trousers", Links: []service.WantLink{
			{ID: linkID, URL: "https://www.vinted.co.uk/items/2-wool-pleats", Title: "Wool pleats", HasPreviewImage: true},
			{ID: uuid.Must(uuid.NewV7()), URL: "https://www.vinted.co.uk/items/1-cotton-pleats"},
			{ID: uuid.Must(uuid.NewV7()), URL: "https://www.vinted.co.uk/items/3-cotton-pleats"},
		}},
		{ID: uuid.Must(uuid.NewV7()), Kind: service.WantProduct, Name: "Loafers", Links: []service.WantLink{
			{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/loafers"},
		}},
	}}
	var buf bytes.Buffer
	for _, want := range view.Wants {
		require.NoError(t, pages.WishlistCard(pages.WishlistCardInput{Want: want}).Render(t.Context(), &buf))
	}
	html := buf.String()
	require.Contains(t, html, "Wool pleats")
	require.Equal(t, 2, strings.Count(html, ">cotton pleats "))
	require.Contains(t, html, fmt.Sprintf(`src="/wishlist/%s/links/%s/image"`, styleID, linkID))
	require.Contains(t, html, `name="url" required`)
	require.Contains(t, html, `href="https://shop.example/loafers"`)
	require.Contains(t, html, "shop.example · preview unavailable")
}

func TestUnitWishlistCardUsualSizes(t *testing.T) {
	mine := []service.MySize{
		{Category: "Shoes", Brand: "Red Wing", Size: service.Size{System: service.SizeUK, Value: "8.5"}},
		{Category: "Shoes", Size: service.Size{System: service.SizeUK, Value: "9"}},
		{Category: "Tops", Size: service.Size{System: service.SizeChest, Value: "40"}},
		{Category: "Tops", Size: service.Size{System: service.SizeLetter, Value: "M"}},
	}
	for _, tt := range []struct {
		name     string
		want     service.Want
		contains []string
		absent   []string
	}{
		{
			name: "brand and category",
			want: service.Want{
				Kind: service.WantProduct, Name: "Boots", Brand: "Red Wing", Category: "Shoes",
				Size: &service.Size{System: service.SizeUK, Value: "9"},
			},
			contains: []string{"You&#39;re usually UK 8.5 in Red Wing, UK 9 in shoes", "Planned: UK 9"},
		},
		{
			name:     "tops and shirts",
			want:     service.Want{Kind: service.WantStyle, Name: "Oxford shirt", Category: "Tops"},
			contains: []string{"You&#39;re usually M in tops, Chest 40 in shirts"},
		},
		{
			name:   "no category",
			want:   service.Want{Kind: service.WantStyle, Name: "Jacket"},
			absent: []string{"usually", "Planned"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			require.NoError(t, pages.WishlistCard(pages.WishlistCardInput{Want: tt.want, Mine: mine}).Render(t.Context(), &buf))
			for _, s := range tt.contains {
				require.Contains(t, buf.String(), s)
			}
			for _, s := range tt.absent {
				require.NotContains(t, buf.String(), s)
			}
		})
	}
}

func TestUnitWishlistPageUniqueIDs(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, pages.WishlistNew().Render(t.Context(), &buf))
	html := stripTemplates(buf.String())

	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(html, -1) {
		require.False(t, ids[m[1]], "duplicate id %s", m[1])
		ids[m[1]] = true
	}
	require.Contains(t, ids, "want-new-size_system")
	require.Contains(t, buf.String(), `id="want-new-size_value"`)
	for _, m := range regexp.MustCompile(`<label for="([^"]+)"`).FindAllStringSubmatch(html, -1) {
		require.Contains(t, buf.String(), fmt.Sprintf(`id="%s"`, m[1]), "label for=%s has no matching id", m[1])
	}
}

func TestUnitWishlistProductPage(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))
	link := uuid.Must(uuid.FromString("edc28361-9543-429b-b782-386b64b6179f"))
	photo := uuid.Must(uuid.FromString("8972c746-a318-4008-9358-7acb3fa76812"))
	checked := time.Now().Add(-49 * time.Hour)
	shop := service.WantLink{
		ID: link, URL: "https://www.uniqlo.com/uk/overshirt", Title: "Linen-blend overshirt", Brand: "Uniqlo",
		Price: &service.Money{Minor: 3990, Currency: "GBP"}, CheckedAt: &checked, HasPreviewImage: true,
	}

	for _, tt := range []struct {
		name     string
		want     service.Want
		contains []string
		noscript []string
		absent   []string
	}{
		{
			name: "style want",
			want: service.Want{ID: id, Kind: service.WantStyle, Name: "Olive overshirt", Category: "Outerwear", PhotoIDs: []uuid.UUID{photo}, Links: []service.WantLink{shop}},
			contains: []string{
				"Where to buy", "Uniqlo · Linen-blend overshirt", "£39.90",
				fmt.Sprintf(`src="/wishlist/%s/links/%s/image"`, id, link),
				fmt.Sprintf(`src="/wishlist/%s/photos/%s"`, id, photo),
				"Add a shop link", fmt.Sprintf(`hx-post="/wishlist/%s/links"`, id),
				"Photo or paste", "@paste.window", `closest?.(&#39;input, textarea, select, [contenteditable]&#39;)`, `enctype="multipart/form-data" hx-post`,
				fmt.Sprintf(`hx-get="/wishlist/%s/edit"`, id), "Bought it →", `aria-label="More actions"`,
				`aria-label="Remove reference photo 1"`,
			},
			noscript: []string{
				fmt.Sprintf(`action="/wishlist/%s/photos" enctype="multipart/form-data"`, id),
				fmt.Sprintf(`action="/wishlist/%s/links/%s/refresh"`, id, link),
				fmt.Sprintf(`action="/wishlist/%s/links/%s/remove"`, id, link),
				fmt.Sprintf(`action="/wishlist/%s/remove"`, id),
				`class="hidden noscript:block"`, "Remove want", "noscript:grid!", "noscript:hidden",
			},
		},
		{
			name:     "product want",
			want:     service.Want{ID: id, Kind: service.WantProduct, Name: "Suede loafers", Category: "Shoes", Links: []service.WantLink{shop}},
			contains: []string{"Where to buy", "£39.90", "Check price", `aria-label="Buy check"`},
			noscript: []string{
				fmt.Sprintf(`action="/wishlist/%s/links/%s/check-price"`, id, link),
				fmt.Sprintf(`action="/wishlist/%s/links/%s/brand"`, id, link),
				fmt.Sprintf(`action="/wishlist/%s/links/%s/photos" enctype="multipart/form-data"`, id, link),
			},
			absent:   []string{"Add a shop link"},
		},
		{
			name:     "style want without links",
			want:     service.Want{ID: id, Kind: service.WantStyle, Name: "Navy chinos", Category: "Bottoms"},
			contains: []string{"Add a shop link", "Add a reference photo"},
			absent:   []string{`aria-label="Buy check"`},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			require.NoError(t, pages.WishlistCard(pages.WishlistCardInput{Want: tt.want}).Render(t.Context(), &buf))

			html := buf.String()
			for _, s := range tt.contains {
				require.Contains(t, html, s)
			}
			for _, s := range tt.absent {
				require.NotContains(t, html, s)
			}
			require.NotContains(t, html, "<summary")
			require.NotContains(t, html, "<details")
			for _, s := range tt.noscript {
				require.Contains(t, html, s)
			}
			requireFileInputsInFileDrop(t, html)
		})
	}
}

func TestUnitWishlistEditForm(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))
	want := service.Want{ID: id, Kind: service.WantStyle, Name: "Olive overshirt", Notes: "Boxy"}

	for _, tt := range []struct {
		name string
		view templ.Component
		page bool
	}{
		{name: "fragment", view: pages.WishlistEditForm(want)},
		{name: "page", view: pages.WishlistEditPage(want), page: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			require.NoError(t, tt.view.Render(t.Context(), &buf))

			html := buf.String()
			require.Contains(t, html, fmt.Sprintf(`action="/wishlist/%s/edit"`, id))
			require.Equal(t, !tt.page, strings.Contains(html, fmt.Sprintf(`hx-post="/wishlist/%s/edit"`, id)))
			require.Contains(t, html, "Save changes")
			require.Contains(t, html, "Boxy")
			require.Equal(t, !tt.page, strings.Contains(html, "$root.remove()"))
			require.Equal(t, tt.page, strings.Contains(html, "<html"))
		})
	}
}

func requireFileInputsInFileDrop(t *testing.T, html string) {
	t.Helper()
	forms := regexp.MustCompile(`(?s)<form[^>]*>.*?</form>`).FindAllString(html, -1)
	inputs := 0
	for _, form := range forms {
		n := strings.Count(form, `type="file"`)
		if n > 0 && strings.Contains(form, `class="hidden flex-wrap items-end gap-2 noscript:flex"`) {
			require.Contains(t, form, `enctype="multipart/form-data"`)
			require.Contains(t, form, "Upload photo")
		} else if n > 0 {
			require.Contains(t, form, `hx-trigger="change"`, "file input outside an auto-submitting FileDrop")
			require.Contains(t, form, `x-ref="input"`, "file input outside FileDrop")
		}
		inputs += n
	}
	require.Equal(t, strings.Count(html, `type="file"`), inputs)
}

func stripTemplates(html string) string {
	var out strings.Builder
	depth := 0
	tag := regexp.MustCompile(`<(/?)template[\s>]`)
	for len(html) > 0 {
		loc := tag.FindStringSubmatchIndex(html)
		if loc == nil {
			if depth == 0 {
				out.WriteString(html)
			}
			break
		}
		if depth == 0 {
			out.WriteString(html[:loc[0]])
		}
		if loc[2] == loc[3] {
			depth++
		} else {
			depth--
		}
		html = html[loc[1]-1:]
	}
	return out.String()
}
