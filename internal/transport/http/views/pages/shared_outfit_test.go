package pages_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/layouts"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitSharedPagesHideOwnerEmail(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{Name: "Weekend"}
	tests := []struct {
		name, owner          string
		wantHeader, wantLock string
	}{
		{name: "real name", owner: "Sam", wantHeader: `Viewing <span class="font-bold">Sam</span>'s outfit`, wantLock: "Sam shared this with a password"},
		{name: "padded name", owner: "  Sam ", wantHeader: `Viewing <span class="font-bold">Sam</span>'s outfit`, wantLock: "Sam shared this with a password"},
		{name: "email as name", owner: "sam@example.com", wantHeader: "Viewing a shared outfit", wantLock: "This outfit is password protected"},
		{name: "blank name", owner: "  ", wantHeader: "Viewing a shared outfit", wantLock: "This outfit is password protected"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var page bytes.Buffer
			require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok", OwnerName: tt.owner}, outfit).Render(t.Context(), &page))
			assert.Contains(t, page.String(), tt.wantHeader)

			var lock bytes.Buffer
			require.NoError(t, pages.ShareUnlock(pages.ShareUnlockView{OwnerName: tt.owner, Action: "/s/tok/unlock"}).Render(t.Context(), &lock))
			assert.Contains(t, lock.String(), tt.wantLock)

			for _, body := range []string{page.String(), lock.String()} {
				assert.NotContains(t, body, "@example.com")
			}
		})
	}
}

func TestUnitSharedOutfitDetailSizes(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		Name: "Weekend",
		Items: []service.Item{
			{
				ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear",
				Size: service.ItemSize{
					Main:    &service.Size{System: service.SizeUKTailored, Value: "38R"},
					Extra:   []service.Size{{System: service.SizeEUTailored, Value: "48R"}},
					Fit:     service.FitSmall,
					FitNote: "Tight in the shoulders",
				},
			},
			{ID: uuid.Must(uuid.NewV7()), Name: "Scarf", Category: "Accessories"},
		},
	}

	tests := []struct {
		name          string
		view          layouts.ShareView
		want          []string
		wantNotInBody []string
	}{
		{name: "hidden by default", view: layouts.ShareView{Token: "tok"}, wantNotInBody: []string{"UK tailored", "38R", "Runs small", "Tight in the shoulders"}},
		{name: "shown when on", view: layouts.ShareView{Token: "tok", ShowSizes: true}, want: []string{"UK 38R / EU 48R", "Runs small"}, wantNotInBody: []string{"Tight in the shoulders"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.SharedOutfitDetail(tt.view, outfit).Render(t.Context(), &buf))
			for _, s := range tt.want {
				assert.Contains(t, buf.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, buf.String(), s)
			}
		})
	}
}

func TestUnitSharedOutfitDetailReadOnly(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		Name:        "Weekend",
		Description: "Saturday market run",
		Seasons:     []string{"summer"},
		Tags:        []string{"casual"},
		CreatedAt:   time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		Items: []service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Linen Shirt", Category: "Tops", Brand: "Uniqlo", ImageURL: "/images/shirt.png"},
		},
	}

	var buf bytes.Buffer
	require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok", OwnerName: "Sam"}, outfit).Render(t.Context(), &buf))
	body := buf.String()

	for _, s := range []string{"Weekend", "Saturday market run", "Linen Shirt", "Uniqlo", `alt="Linen Shirt"`} {
		assert.Contains(t, body, s)
	}
	for _, s := range []string{"casual", "May 1, 2026", "Created"} {
		assert.NotContains(t, body, s)
	}
	assert.NotContains(t, body, `href="/items/`)
}

func TestUnitOutfitDetailHidesSizes(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		Name: "Weekend",
		Items: []service.Item{{
			ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear",
			Size: service.ItemSize{Main: &service.Size{System: service.SizeUKTailored, Value: "38R"}},
		}},
	}

	var buf bytes.Buffer
	require.NoError(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: outfit, Today: time.Time{}}).Render(t.Context(), &buf))
	assert.Contains(t, buf.String(), "Coat")
	assert.NotContains(t, buf.String(), "UK 38R")
}

func TestUnitSharedOutfitDetailFlatLay(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{Name: "Layers", Items: []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Grey tee", Category: "Tops"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Navy cap", Category: "Accessories", AccessoryType: "Hat"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Tee shirt", Category: "Tops"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Red bag", Category: "Accessories", AccessoryType: "Bag"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Sneakers", Category: "Shoes"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Chinos", Category: "Bottoms"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Summer dress", Category: "Dresses"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Bomber", Category: "Outerwear"},
	}}

	var buf bytes.Buffer
	require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok"}, outfit).Render(t.Context(), &buf))
	body := buf.String()

	for _, name := range []string{"Bomber", "Summer dress", "Grey tee", "Chinos", "Sneakers", "Navy cap", "Red bag"} {
		assert.Contains(t, body, fmt.Sprintf(">%s</span>", name))
	}
	for _, section := range []string{"Upper", "Lower", "Accessories"} {
		assert.Contains(t, body, fmt.Sprintf("uppercase\">%s</h2>", section))
	}
	tile := func(name string) int { return strings.Index(body, fmt.Sprintf(">%s</span>", name)) }
	assert.Less(t, tile("Bomber"), tile("Summer dress"))
	assert.Less(t, tile("Summer dress"), tile("Grey tee"))
	assert.Less(t, tile("Grey tee"), tile("Chinos"))
	assert.Less(t, tile("Chinos"), tile("Sneakers"))
	assert.Less(t, tile("Sneakers"), tile("Navy cap"))
	assert.Less(t, tile("Navy cap"), tile("Red bag"))
	assert.Equal(t, 8, strings.Count(sharedFlatLayHTML(t, body), "@click=\"openItem("))
}

func TestUnitSharedOutfitDetailFlatLayHidesEmptyRows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		items      []service.Item
		wantShown  []string
		wantHidden []string
	}{
		{name: "tops only", items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}}, wantShown: []string{"Upper"}, wantHidden: []string{"Lower", "Accessories"}},
		{name: "bottoms and shoes only", items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"}, {ID: uuid.Must(uuid.NewV7()), Name: "Boots", Category: "Shoes"}}, wantShown: []string{"Lower"}, wantHidden: []string{"Upper", "Accessories"}},
		{name: "accessories only", items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Belt", Category: "Accessories", AccessoryType: "Belt"}}, wantShown: []string{"Accessories"}, wantHidden: []string{"Upper", "Lower"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok"}, service.Outfit{Name: "Fit check", Items: tt.items}).Render(t.Context(), &buf))
			body := buf.String()
			for _, section := range tt.wantShown {
				assert.Contains(t, body, fmt.Sprintf("uppercase\">%s</h2>", section))
			}
			for _, section := range tt.wantHidden {
				assert.NotContains(t, body, fmt.Sprintf("uppercase\">%s</h2>", section))
			}
		})
	}
}

func TestUnitSharedOutfitDetailPhotos(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		Name: "Weekend",
		Photos: []service.OutfitPhoto{
			{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/outfits/cover.png"},
			{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/outfits/wide.png"},
		},
		Cover: "/images/outfits/cover.png",
		Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}},
	}

	var buf bytes.Buffer
	require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok"}, outfit).Render(t.Context(), &buf))
	body := buf.String()

	assert.Contains(t, body, "md:col-span-2")
	assert.Contains(t, body, "md:col-span-3")
	assert.Contains(t, body, `src="/images/outfits/cover.png?w=`)
	assert.Contains(t, body, `:src="photos[photoIdx].thumb"`)
	assert.NotContains(t, body, `src="/images/outfits/cover.png"`, "full size never loads up front")
	assert.Contains(t, body, `<div x-show="lightbox" x-cloak`)
	assert.Contains(t, body, `@click="lightbox = { src: photos[photoIdx].src, alt: outfitName, label: 'Outfit photo' }"`)
	assert.Contains(t, body, `:src="lightbox?.src"`)
	assert.Contains(t, body, `data-name="Weekend"`)
	assert.Contains(t, body, `lightbox = null`)
	assert.Contains(t, body, `loading="lazy"`)
	assert.Contains(t, body, "/images/outfits/wide.png?w=")
	assert.Contains(t, body, `aria-label="Show Cover"`)
	assert.Contains(t, body, `aria-label="Show Photo"`)
}

func TestUnitSharedOutfitDetailPhotosHiddenWhenEmpty(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{Name: "Weekend", Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}}}

	var buf bytes.Buffer
	require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok"}, outfit).Render(t.Context(), &buf))
	body := buf.String()

	assert.Contains(t, body, "md:col-span-5")
	assert.NotContains(t, body, "md:col-span-2")
	assert.Contains(t, body, `x-show="lightbox"`, "item photos still open full size")
	assert.Contains(t, body, "1 item</p>")
	assert.NotContains(t, body, "item ·")
}

func TestUnitSharedOutfitDetailDialogData(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{Name: "Weekend", Items: []service.Item{{
		ID: uuid.Must(uuid.NewV7()), Name: "Jumper", Category: "Outerwear", Brand: "Uniqlo",
		Color: "Cream", ColorSwatch: "Beige", SourceURL: "https://uniqlo.com/product/123",
		Description: "Chunky rib knit", Materials: []service.Material{{Name: "cotton", Percent: ptr(70)}, {Name: "wool", Percent: ptr(30)}},
		Price:  &service.Money{Minor: 5900, Currency: "GBP"},
		Photos: []service.ItemPhoto{{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/items/jumper-back.png"}},
	}}}

	var buf bytes.Buffer
	require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok", ShowSizes: true}, outfit).Render(t.Context(), &buf))
	body := buf.String()

	assert.Contains(t, body, `:src="current.gallery[galleryIdx]?.thumb"`)
	assert.Contains(t, body, `@click="lightbox = { src: current.gallery[galleryIdx].src, alt: current.name, label: 'Item photo' }"`)
	assert.Contains(t, body, `:src="g.thumb"`)
	assert.Contains(t, body, `{&#34;src&#34;:&#34;/images/items/jumper-back.png&#34;,&#34;thumb&#34;:&#34;/images/items/jumper-back.png?w=480&#34;}`)
	assert.Contains(t, body, "current.shop")
	assert.Contains(t, body, "uniqlo.com/product/123")
	assert.Contains(t, body, "current.materials")
	assert.Contains(t, body, "70% cotton, 30% wool")
	assert.Contains(t, body, "bg-cat-outerwear")
	assert.NotContains(t, body, "59.00")
	assert.NotContains(t, body, "GBP")
}

func TestUnitSharedOutfitDetailItemColour(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		item       service.Item
		wantDot    string
		wantColour string
	}{
		{name: "stored swatch", item: service.Item{Color: "Burgundy cable knit", ColorSwatch: "Burgundy"}, wantDot: "bg-swatch-burgundy", wantColour: "Burgundy cable knit"},
		{name: "pattern swatch", item: service.Item{Color: "Breton top", ColorSwatch: "Stripes"}, wantDot: "swatch-stripes", wantColour: "Breton top"},
		{name: "matched from colour text", item: service.Item{Color: "Navy wax"}, wantDot: "bg-swatch-navy", wantColour: "Navy wax"},
		{name: "swatch without colour text", item: service.Item{ColorSwatch: "Green"}, wantDot: "bg-swatch-green", wantColour: "Green"},
		{name: "colour text without swatch", item: service.Item{Color: "Heather"}, wantColour: "Heather"},
		{name: "no colour", item: service.Item{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := tt.item
			item.ID, item.Name, item.Category = uuid.Must(uuid.NewV7()), "Jumper", "Tops"
			outfit := service.Outfit{Name: "Weekend", Items: []service.Item{item}}

			var buf bytes.Buffer
			require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok"}, outfit).Render(t.Context(), &buf))
			lay := sharedFlatLayHTML(t, buf.String())

			if tt.wantDot != "" {
				assert.Contains(t, lay, tt.wantDot)
			} else {
				assert.NotContains(t, lay, "swatch-")
			}
			if tt.wantColour != "" {
				assert.Contains(t, lay, fmt.Sprintf(`<span class="truncate">%s</span>`, tt.wantColour))
			} else {
				assert.NotContains(t, lay, `<span class="truncate">`)
			}
		})
	}
}

func TestUnitSharedOutfitDetailCard(t *testing.T) {
	t.Parallel()

	gbp := &service.Money{Minor: 9000, Currency: "GBP"}
	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		missing []string
	}{
		{
			name: "public card without wear or cost data",
			outfit: service.Outfit{
				Name: "Weekend", WornCount: 7, LastWorn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
				Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear", Brand: "Arket", WearCount: 12, Price: gbp}},
			},
			want:    []string{`id="outfit-card"`, ">Colours</dt>", ">Brands</dt>"},
			missing: []string{"£", "Per wear", "Last worn", "20 Dec 2026", "12×", "7×"},
		},
		{
			name:    "no card for an empty outfit",
			outfit:  service.Outfit{Name: "Empty"},
			missing: []string{`id="outfit-card"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok"}, tt.outfit))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitSharedOutfitDetailSentence(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		items   []service.Item
		want    []string
		missing []string
	}{
		{
			name: "items become pills inside the sentence",
			items: []service.Item{
				{ID: uuid.Must(uuid.NewV7()), Name: "Dark Jeans", Category: "Bottoms"},
				{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops", ImageURL: "/img/tee.jpg"},
			},
			want: []string{
				`id="shared-sentence"`,
				"Wearing a <button",
				`@click="openItem(1)"`,
				"bg-cat-tops text-cat-tops-text",
				`<span class="border-border bg-photo grid h-8 w-8 shrink-0 place-items-center overflow-hidden rounded-full border-2 md:h-11 md:w-11"><img src="/img/tee.jpg"`,
				"White Tee</button> and <button",
				"Dark Jeans</button>.",
			},
		},
		{
			name:    "no sentence without items",
			missing: []string{`id="shared-sentence"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok"}, service.Outfit{Name: "Weekend", Items: tt.items}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitSharedOutfitDetailReceipt(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		ID:        uuid.Must(uuid.FromString("0198a3bf-7f3a-7c21-9d4e-1a2b7f3a9c21")),
		Name:      "Weekend",
		WornCount: 7,
		Items: []service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Bomber", Category: "Outerwear", WearCount: 13, Price: &service.Money{Minor: 9000, Currency: "GBP"}},
			{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops", WearCount: 21, Price: &service.Money{Minor: 1250, Currency: "GBP"}},
		},
	}

	tests := []struct {
		name   string
		url    string
		wantQR bool
	}{
		{name: "qr to the share url", url: "https://threads.example/s/tok", wantQR: true},
		{name: "barcode only without a url"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok", URL: tt.url}, outfit))

			start := strings.Index(html, `id="shared-receipt"`)
			require.GreaterOrEqual(t, start, 0)
			receipt := html[start:]
			receipt = receipt[:strings.Index(receipt, "</section>")]
			for _, s := range []string{"GO THREADS", "Weekend", "Bomber", "Outerwear", "Tee", "Tops", `aria-label="Barcode OUT-7F3A9C21"`, ">OUT-7F3A9C21</figcaption>"} {
				assert.Contains(t, receipt, s)
			}
			for _, s := range []string{"£", "90.00", "12.50", "worn", "×", "COST", "PER WEAR", "priced"} {
				assert.NotContains(t, receipt, s)
			}
			assert.Equal(t, tt.wantQR, strings.Contains(receipt, `aria-label="QR code to the shared outfit"`))
		})
	}
}

func TestUnitSharedOutfitDetailOGTags(t *testing.T) {
	t.Parallel()

	smart := func(name, category string) service.Item {
		return service.Item{Name: name, Category: category, Formality: "smart_casual"}
	}
	four := []service.Item{smart("Navy Blazer", "Outerwear"), smart("Oxford Shirt", "Tops"), smart("Chinos", "Bottoms"), {Name: "Loafers", Category: "Shoes", Formality: "casual"}}
	photos := []service.OutfitPhoto{{ImageURL: "/images/outfits/u/p1.jpg"}, {ImageURL: "/images/outfits/u/p2.jpg"}}
	view := layouts.ShareView{Token: "tok", OwnerName: "Haseeb", BaseURL: "https://threads.example", URL: "https://threads.example/s/tok"}
	office := service.Outfit{Name: "Office Friday", Items: four, Cover: "/images/outfits/u/cover.jpg", Photos: photos}

	tests := []struct {
		name      string
		view      layouts.ShareView
		outfit    service.Outfit
		want      []string
		wantNotIn []string
	}{
		{
			name:   "cover photo, owner and formality",
			view:   view,
			outfit: office,
			want: []string{
				`<meta property="og:title" content="Office Friday">`,
				`<meta property="og:description" content="4 pieces · Smart casual · by Haseeb">`,
				fmt.Sprintf(`<meta property="og:image" content="https://threads.example/s/tok/og.png?v=%s">`, ogVersion(office, "Haseeb")),
				`<meta property="og:image:width" content="1200">`,
				`<meta property="og:image:height" content="630">`,
				`<meta property="og:image:type" content="image/png">`,
				`<meta property="og:image:alt" content="Outfit card for Office Friday">`,
				`<meta name="twitter:image:alt" content="Outfit card for Office Friday">`,
				`<meta property="og:url" content="https://threads.example/s/tok">`,
				`<meta property="og:type" content="website">`,
				`<meta name="twitter:card" content="summary_large_image">`,
			},
			wantNotIn: []string{`/images/outfits/u/cover.jpg">`},
		},
		{
			name:   "no photos still gets the card image",
			view:   view,
			outfit: service.Outfit{Name: "Office Friday", Items: four[:1]},
			want: []string{
				`<meta property="og:description" content="1 piece · Smart casual · by Haseeb">`,
				fmt.Sprintf(`<meta property="og:image" content="https://threads.example/s/tok/og.png?v=%s">`, ogVersion(service.Outfit{Name: "Office Friday", Items: four[:1]}, "Haseeb")),
				`<meta name="twitter:card" content="summary_large_image">`,
			},
		},
		{
			name:      "email owner and no formality are left out",
			view:      layouts.ShareView{Token: "tok", OwnerName: "sam@example.com", BaseURL: "https://threads.example", URL: "https://threads.example/s/tok"},
			outfit:    service.Outfit{Name: "Weekend", Items: []service.Item{{Name: "Tee", Category: "Tops"}, {Name: "Jeans", Category: "Bottoms"}}},
			want:      []string{`<meta property="og:description" content="2 pieces">`},
			wantNotIn: []string{"@example.com"},
		},
		{
			name:   "empty outfit keeps only the owner",
			view:   view,
			outfit: service.Outfit{Name: "Draft"},
			want:   []string{`<meta property="og:description" content="by Haseeb">`},
		},
		{
			name:   "name is attribute-escaped",
			view:   view,
			outfit: service.Outfit{Name: `"Best" <fit>`},
			want:   []string{`<meta property="og:title" content="&#34;Best&#34; &lt;fit&gt;">`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.SharedOutfitDetail(tt.view, tt.outfit))

			head := html[:strings.Index(html, "</head>")]
			for _, s := range tt.want {
				assert.Contains(t, head, s)
			}
			for _, s := range tt.wantNotIn {
				assert.NotContains(t, head, s)
			}
		})
	}
}

func TestUnitSharedCollectionDetailHasNoOGTags(t *testing.T) {
	t.Parallel()

	html := render(t, pages.SharedCollectionDetail(layouts.ShareView{Token: "tok", OwnerName: "Haseeb", BaseURL: "https://threads.example"}, service.Collection{Name: "Summer"}, nil))

	assert.NotContains(t, html, `property="og:`)
	assert.NotContains(t, html, `name="twitter:card"`)
}

func sharedFlatLayHTML(t *testing.T, body string) string {
	t.Helper()

	start := strings.Index(body, `aria-label="Outfit flat lay"`)
	end := strings.Index(body, `role="dialog"`)
	require.True(t, start >= 0 && end > start, "flat lay and dialog markers present")
	return body[start:end]
}

func ptr[T any](v T) *T { return &v }

func ogVersion(outfit service.Outfit, owner string) string {
	return components.OutfitOGCard(components.OutfitOGCardInput{Outfit: outfit, Owner: owner}).Version()
}
