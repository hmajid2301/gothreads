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
	require.NoError(t, pages.Wishlist(view).Render(t.Context(), &buf))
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
	view := pages.WishlistView{
		Wants: []service.Want{
			{ID: uuid.Must(uuid.NewV7()), Kind: service.WantStyle, Name: "Jacket", Category: "Tops"},
			{ID: uuid.Must(uuid.NewV7()), Kind: service.WantStyle, Name: "Boots", Category: "Shoes"},
		},
	}
	var buf bytes.Buffer
	require.NoError(t, pages.Wishlist(view).Render(t.Context(), &buf))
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
