package pages_test

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"testing"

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

	for _, text := range []string{`href="/wishlist/new"`, fmt.Sprintf(`href="/wishlist/%s"`, id), "Chore jacket", "Outerwear", "1 listing"} {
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
	require.Contains(t, html, ">2. cotton pleats ")
	require.Contains(t, html, ">3. cotton pleats ")
	require.Contains(t, html, fmt.Sprintf(`src="/wishlist/%s/links/%s/image"`, styleID, linkID))
	require.Equal(t, 1, strings.Count(html, "/image\""))
	require.Contains(t, html, `name="urls"`)
	require.Contains(t, html, `value="https://shop.example/loafers"`)
	require.Contains(t, html, "Preview unavailable")
}

func TestUnitWishlistCardUsualSizes(t *testing.T) {
	mine := []service.MySize{
		{Category: "Shoes", Brand: "Red Wing", Size: service.Size{System: service.SizeUK, Value: "8.5"}},
		{Category: "Shoes", Size: service.Size{System: service.SizeUK, Value: "9"}},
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
