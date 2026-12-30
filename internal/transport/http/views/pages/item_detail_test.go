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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/carelabel"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemCareInstructions(t *testing.T) {
	item := service.Item{
		CareInstructions: []carelabel.Instruction{{Kind: carelabel.DryFlat, Text: "Dry flat <in shade>", Shade: true}, {Kind: carelabel.Other, Text: "Reshape when damp"}},
		WashingDetails:   "My notes",
		CareAI:           "AI suggestion",
	}

	var got bytes.Buffer
	require.NoError(t, pages.ItemCare(item, false).Render(t.Context(), &got))

	assert.Contains(t, got.String(), "Dry flat &lt;in shade&gt;")
	assert.Contains(t, got.String(), "Reshape when damp")
	assert.Contains(t, got.String(), "My notes")
	assert.Contains(t, got.String(), "Care tips for this item")
	assert.Equal(t, 1, strings.Count(got.String(), "<svg"))
}

func TestUnitArchivedItemRendering(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	active := service.Item{ID: itemID, Name: "Tee", Category: "Tops"}
	archived := service.Item{ID: itemID, Name: "Tee", Category: "Tops", Archived: true, ArchivedNote: "sold on Vinted"}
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
			page:    pages.ItemDetail(active, nil),
			want:    []string{fmt.Sprintf(`hx-post="/items/%s/archive"`, itemID), "Wardrobe / Tops", "Wear today", fmt.Sprintf(`href="/items/%s/edit"`, itemID), `name="then" value="wardrobe"`},
			missing: []string{"/unarchive", ">Archived<", "Wear It Today", "worn_on"},
		},
		{
			name:    "archived item offers unarchive and shows chip",
			page:    pages.ItemDetail(archived, nil),
			want:    []string{fmt.Sprintf(`hx-post="/items/%s/unarchive"`, itemID), "Archived", "sold on Vinted", ">No reason</span>"},
			missing: []string{`>Archive</button>`},
		},
		{
			name: "gallery shows extra photos with owner controls",
			page: pages.ItemDetail(service.Item{ID: itemID, Name: "Tee", ImageURL: "/images/front.png", Photos: []service.ItemPhoto{{ID: photoID, ImageURL: "/images/back.png"}}}, nil),
			want: []string{`id="item-gallery"`, `src="/images/back.png?w=480"`, `src="/images/front.png" :src`, "1 / 2", fmt.Sprintf(`/photos/%s/cover"`, photoID), fmt.Sprintf(`hx-delete="/items/%s/photos/%s"`, itemID, photoID), fmt.Sprintf(`hx-post="/items/%s/photos"`, itemID)},
		},
		{
			name: "edit form prefills care and acquired",
			page: pages.EditItem(pages.EditItemInput{Item: service.Item{ID: itemID, Name: "Tee", WashingDetails: "Hand wash only", AcquiredOn: &acquired}}),
			want: []string{`name="acquired_on"`, `value="2024-03-15"`, `name="washing_details"`, "Hand wash only"},
		},
		{
			name: "edit form follows the outdoor rule",
			page: pages.EditItem(pages.EditItemInput{Item: service.Item{ID: itemID, Name: "Scarf", Category: "Accessories", AccessoryType: "Scarf"}}),
			want: []string{`name="outdoor_layer"`, "Outdoor layer — taken off indoors", `outdoorMode: &#39;default&#39;`, `outdoor: true`, `x-model="accessoryType"`, "Reset to default"},
		},
		{
			name: "edit form offers outerwear types and follows their outdoor rule",
			page: pages.EditItem(pages.EditItemInput{Item: service.Item{ID: itemID, Name: "Mac", Category: "Outerwear", OuterwearType: "Raincoat"}}),
			want: []string{
				`x-show="category === 'Outerwear'" x-cloak`, `name="outerwear_type"`, `x-model="outerwearType"`, `<option value="Raincoat" selected>`, `<option value="Jumper">`,
				`outerwearType: &#34;Raincoat&#34;`, `outdoor: true`, `this.category === &#39;Outerwear&#39; &amp;&amp; [&#34;Jacket&#34;,&#34;Coat&#34;,&#34;Raincoat&#34;].includes(this.outerwearType)`,
			},
		},
		{
			name: "edit form keeps a jumper indoors",
			page: pages.EditItem(pages.EditItemInput{Item: service.Item{ID: itemID, Name: "Jumper", Category: "Outerwear", OuterwearType: "Jumper"}}),
			want: []string{`<option value="Jumper" selected>`, `outdoorMode: &#39;default&#39;`, `outdoor: false`},
		},
		{
			name: "edit form shows an override",
			page: pages.EditItem(pages.EditItemInput{Item: service.Item{ID: itemID, Name: "Parka", Category: "Outerwear", OutdoorLayer: &outdoor}}),
			want: []string{`outdoorMode: &#39;override&#39;`, `outdoor: true`},
		},
		{
			name: "outfit dims archived item",
			page: pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{Name: "Fit", Items: []service.Item{archived}}, Today: time.Time{}}),
			want: []string{"hover:-translate-y-0.5 opacity-50"},
		},
		{
			name:    "outfit shows active item normally",
			page:    pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{Name: "Fit", Items: []service.Item{active}}, Today: time.Time{}}),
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

func TestUnitItemDetailFactChips(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	percent := 100

	tests := []struct {
		name    string
		item    service.Item
		want    []string
		missing []string
	}{
		{
			name: "chips for colour, brand, size, material and fit",
			item: service.Item{
				ID: itemID, Name: "Rust Bomber Jacket", Brand: "Arket", Color: "Rust", ColorSwatch: "Orange", Category: "Outerwear", Seasons: []string{"spring", "autumn"},
				Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}}, Materials: []service.Material{{Name: "Nylon", Percent: &percent}},
				Fit: service.ItemFit{Level: service.FitWell},
			},
			want: []string{
				`id="item-chips"`, "bg-swatch-orange", "Rust</li>", ">Arket</li>", ">Size M</li>", ">100% Nylon</li>",
				`href="#fit"`, "bg-secondary text-ink ring-ink", ">Fits well</a>",
				">Outerwear · Spring, Autumn</p>", "Wardrobe / Outerwear",
			},
			missing: []string{"Arket · Rust"},
		},
		{
			name: "the kind line keeps the outerwear type and formality",
			item: service.Item{ID: itemID, Name: "Navy Check Suit", Brand: "Suitsupply", Color: "Navy", Category: "Outerwear", OuterwearType: "Suit", Formality: "smart", Seasons: []string{"autumn", "winter"}},
			want: []string{">Suit · Smart · Autumn, Winter</p>"},
		},
		{
			name:    "a bare item has no chips",
			item:    service.Item{ID: itemID, Name: "Tee", Category: "Tops"},
			want:    []string{"Wardrobe / Tops", ">Tops</p>"},
			missing: []string{`<li class="border-border bg-card text-foreground inline-flex`, "bg-swatch-", `href="#fit"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetail(tt.item, nil))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitItemDetailHeaderAndState(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	repairID := uuid.Must(uuid.NewV7())
	dropped := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		in      pages.ItemDetailInput
		want    []string
		missing []string
	}{
		{
			name: "header holds back, favourite, edit and more",
			in:   pages.ItemDetailInput{Item: service.Item{ID: itemID, Name: "Tee"}},
			want: []string{`aria-label="Back to wardrobe"`, `id="item-favourite"`, fmt.Sprintf(`href="/items/%s/edit"`, itemID), ">Edit</a>", `aria-label="More actions"`, `<div id="item-state-banner" hidden></div>`},
		},
		{
			name:    "archived swaps the actions for the banner",
			in:      pages.ItemDetailInput{Item: service.Item{ID: itemID, Name: "Tee", Archived: true}},
			want:    []string{`<section id="item-state-banner"`, ">Archived<", ">Unarchive</button>"},
			missing: []string{">Wear today", `id="item-wash"`, `id="laundry-status"`},
		},
		{
			name: "at repair keeps the actions",
			in: pages.ItemDetailInput{
				Item:       service.Item{ID: itemID, Name: "Suit", AtRepair: true, Laundry: service.Laundry{Threshold: 4}},
				OpenRepair: &service.Repair{ID: repairID, DoneBy: "Tailor Joe", DroppedOn: &dropped},
				Today:      "2026-12-16",
			},
			want: []string{"bg-info text-ink", "At Tailor Joe since 2 Dec", ">Mark collected<", "Wear today", `id="item-wash"`},
		},
		{
			name: "drafts keep the actions",
			in:   pages.ItemDetailInput{Item: service.Item{ID: itemID, Name: "New tee", IsDraft: true, Laundry: service.Laundry{Threshold: 4}}},
			want: []string{"bg-highlight text-ink", ">Finish the details<", "Wear today"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetailPage(tt.in))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitItemDetailSentence(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	price := &service.Money{Minor: 12000, Currency: "GBP"}

	tests := []struct {
		name    string
		item    service.Item
		want    []string
		missing []string
	}{
		{
			name: "wears, cost and laundry",
			item: service.Item{ID: itemID, Name: "Jacket", WearCount: 4, Price: price, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}},
			want: []string{
				`<p id="item-sentence"`, `<span id="item-sentence-wears">Worn <span id="wear-count" class="font-bold">`, ">4 times</mark></span>.",
				`<span id="wear-per-wear"> £30.00 a wear, so 116 more and it&#39;s paid itself off.</span>`, `id="laundry-status"`, "Clean · 4 wears left",
			},
			missing: []string{"until wash", "per wear<", "4×"},
		},
		{
			name: "due a wash",
			item: service.Item{ID: itemID, Name: "Jacket", WearCount: 4, Price: price, Laundry: service.Laundry{WearsSinceWash: 9, Threshold: 5}},
			want: []string{">Due a wash<"},
		},
		{
			name:    "never wash has no laundry card",
			item:    service.Item{ID: itemID, Name: "Belt", WearCount: 4, Price: price, Laundry: service.Laundry{WearsSinceWash: 4, Threshold: service.NeverWashThreshold}},
			want:    []string{"£30.00 a wear"},
			missing: []string{`id="laundry-status"`, "Put in wash", "wears left"},
		},
		{
			name:    "no price drops the cost",
			item:    service.Item{ID: itemID, Name: "Tee", WearCount: 4, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}},
			want:    []string{">4 times</mark></span>.", `<span id="wear-per-wear"></span>`},
			missing: []string{"a wear", "£"},
		},
		{
			name:    "unworn item",
			item:    service.Item{ID: itemID, Name: "Tee", Price: price, Laundry: service.Laundry{Threshold: 5}},
			want:    []string{`<span id="item-sentence-wears">Not worn yet.</span>`, `<span id="wear-per-wear"></span>`, "Clean · 5 wears left"},
			missing: []string{`id="wear-count"`, "a wear"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetail(tt.item, nil))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitItemDetailNetCost(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	repairs := func(costs ...service.RepairCost) []service.RepairCost { return costs }
	sold := func(minor int64) service.ArchiveDetails {
		return service.ArchiveDetails{Destination: "sold", Amount: gbp(minor)}
	}

	tests := []struct {
		name    string
		item    service.Item
		want    []string
		missing []string
	}{
		{
			name:    "price only has no breakdown",
			item:    service.Item{ID: itemID, Name: "Tee", WearCount: 10, Price: gbp(8000)},
			want:    []string{`<div id="item-net-cost"`, "£8.00 a wear"},
			missing: []string{"data-net-cost", "Price £80", "paid off"},
		},
		{
			name: "repairs are added",
			item: service.Item{ID: itemID, Name: "Boots", WearCount: 10, Price: gbp(8000), RepairCosts: repairs(service.RepairCost{Total: *gbp(2500), Repairs: 1})},
			want: []string{"data-net-cost", "Price £80 + repairs £25 = ", "<b class=\"text-foreground\">net £105</b>", " · £10.50/wear", "£10.50 a wear"},
		},
		{
			name: "a sale is taken off",
			item: service.Item{
				ID: itemID, Name: "Jacket", WearCount: 10, Price: gbp(8000), Archived: true,
				RepairCosts: repairs(service.RepairCost{Total: *gbp(2500), Repairs: 1}), Archive: sold(3000),
			},
			want: []string{"Price £80 + repairs £25 − sold £30 = ", "net £75</b>", " · £7.50/wear"},
		},
		{
			name: "a profit is shown and paid off",
			item: service.Item{ID: itemID, Name: "Coat", WearCount: 3, Price: gbp(3000), Archived: true, Archive: sold(4500)},
			want: []string{"Price £30 − sold £45 = ", "net −£15 (profit)</b>", " · £0.00/wear", "data-paid-off", "£0.00 a wear, and it&#39;s paid itself off."},
		},
		{
			name: "other currencies are excluded",
			item: service.Item{
				ID: itemID, Name: "Boots", WearCount: 10, Price: gbp(8000),
				RepairCosts: repairs(service.RepairCost{Total: service.Money{Minor: 1500, Currency: "EUR"}, Repairs: 1}),
			},
			want: []string{"Price £80 = ", "net £80</b>", "data-net-excluded", "1 repair in EUR not included"},
		},
		{
			name: "no price shows repairs and sale with a link to add a price",
			item: service.Item{
				ID: itemID, Name: "Gift", WearCount: 2, Archived: true,
				RepairCosts: repairs(service.RepairCost{Total: *gbp(2500), Repairs: 1}), Archive: sold(3000),
			},
			want:    []string{"Repairs £25 · sold £30", "Add a price to see net cost", fmt.Sprintf(`href="/items/%s/edit"`, itemID)},
			missing: []string{"net £", "paid off"},
		},
		{
			name:    "no price and nothing to show",
			item:    service.Item{ID: itemID, Name: "Gift", WearCount: 2},
			want:    []string{`<div id="item-net-cost"`},
			missing: []string{"data-net-cost", "Add a price to see net cost"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetail(tt.item, nil))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitItemCostOOB(t *testing.T) {
	t.Parallel()

	item := service.Item{
		ID: uuid.Must(uuid.NewV7()), WearCount: 9, Price: &service.Money{Minor: 8000, Currency: "GBP"},
		RepairCosts: []service.RepairCost{{Total: service.Money{Minor: 2500, Currency: "GBP"}, Repairs: 1}},
	}

	html := render(t, pages.ItemCostOOB(item, 10))

	assert.Contains(t, html, `<span id="wear-per-wear" hx-swap-oob="true"> £10.50 a wear, so 95 more and it&#39;s paid itself off.</span>`)
	assert.Contains(t, html, `<div id="item-net-cost" hx-swap-oob="true"`)
	assert.Contains(t, html, "net £105</b> · £10.50/wear")
}

func TestUnitItemDetailOutfits(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	firstOutfitID := uuid.Must(uuid.NewV7())
	secondOutfitID := uuid.Must(uuid.NewV7())
	lastWorn := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	first := service.Outfit{
		ID:        firstOutfitID,
		Name:      "Saturday Market Run",
		WornCount: 3,
		LastWorn:  lastWorn,
		Items:     []service.Item{{Name: "Bomber", ImageURL: "/images/bomber.png"}},
	}
	second := service.Outfit{ID: secondOutfitID, Name: "Office Tuesday"}

	tests := []struct {
		name     string
		archived bool
		outfits  []service.Outfit
		want     []string
		missing  []string
	}{
		{
			name:    "one outfit",
			outfits: []service.Outfit{first},
			want: []string{
				"In 1 outfit",
				"Saturday Market Run",
				"Worn 3× · 14 Dec 2026",
				fmt.Sprintf(`href="/outfits/%s"`, firstOutfitID),
				`src="/images/bomber.png?w=480"`,
				fmt.Sprintf(`href="/outfits/new?items=%s"`, itemID), "+ New outfit with this",
			},
			missing: []string{"In 1 outfits"},
		},
		{
			name:    "two outfits",
			outfits: []service.Outfit{first, second},
			want:    []string{"In 2 outfits", "Saturday Market Run", "Office Tuesday"},
		},
		{
			name: "outfit rows show the outfit's fit",
			outfits: []service.Outfit{{ID: secondOutfitID, Name: "Gig", Items: []service.Item{
				{Category: "Shoes", Fit: service.ItemFit{Level: service.FitWell}},
				{Category: "Accessories", Fit: service.ItemFit{Level: service.FitDoesntFit}},
			}}},
			want:    []string{"Gig", "Fits well"},
			missing: []string{"bg-accent text-ink ring-ink"},
		},
		{
			name:    "no outfits only offers the link",
			outfits: nil,
			want:    []string{fmt.Sprintf(`href="/outfits/new?items=%s"`, itemID), "+ New outfit with this"},
			missing: []string{"In 0 outfit", "In 1 outfit", "Saturday Market Run"},
		},
		{
			name:    "empty slice only offers the link",
			outfits: []service.Outfit{},
			want:    []string{fmt.Sprintf(`href="/outfits/new?items=%s"`, itemID), "+ New outfit with this"},
			missing: []string{"In 0 outfit", "In 1 outfit"},
		},
		{
			name:     "archived item lists its outfits without the new outfit link",
			archived: true,
			outfits:  []service.Outfit{first},
			want:     []string{"In 1 outfit", "Saturday Market Run"},
			missing:  []string{"+ New outfit with this"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetail(service.Item{ID: itemID, Name: "Bomber", Category: "Outerwear", Archived: tt.archived}, tt.outfits))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitItemDetailDetails(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	percent := 100
	price := &service.Money{Minor: 12000, Currency: "GBP"}

	tests := []struct {
		name    string
		item    service.Item
		want    []string
		missing []string
	}{
		{
			name: "shows filled details",
			item: service.Item{
				ID:             itemID,
				Name:           "Jacket",
				Size:           service.ItemSize{Main: &service.Size{System: service.SizeUK, Value: "9"}},
				Price:          price,
				Materials:      []service.Material{{Name: "Cotton", Percent: &percent}},
				WashingDetails: "Hand wash only",
				Description:    "Warm jacket",
			},
			want: []string{"<details", "open", "Size", "UK 9", "Price", "120.00 GBP", "Materials", "100% Cotton", "Care", "Hand wash only", "Warm jacket"},
		},
		{
			name: "shows the retailer",
			item: service.Item{ID: itemID, Name: "Overshirt", Price: price, Retailer: "Selfridges & Co"},
			want: []string{`id="item-retailer"`, "Bought at Selfridges &amp; Co"},
		},
		{
			name: "bare item shows add prompts",
			item: service.Item{ID: itemID, Name: "Tee", Category: "Tops"},
			want: []string{
				"Add size", "Add price", "Add materials", "Get care tips",
				fmt.Sprintf(`hx-post="/items/%s/care"`, itemID),
			},
			missing: []string{"Description", "Bought at", `id="item-retailer"`},
		},
		{
			name: "care hints render for materials",
			item: service.Item{ID: itemID, Name: "Boot", Category: "Shoes", Materials: []service.Material{{Name: "Leather"}}},
			want: []string{"General care for leather"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetail(tt.item, nil))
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
			name: "active item offers washing before it is due",
			item: service.Item{ID: itemID, Name: "Tee", Category: "Tops", Laundry: laundry},
			want: []string{
				"Wear today",
				fmt.Sprintf(`hx-post="/items/%s/wear"`, itemID),
				fmt.Sprintf(`hx-post="/items/%s/wash"`, itemID),
				fmt.Sprintf(`hx-put="/items/%s/in-wash"`, itemID),
				">Put in wash<", ">Already washed it<", "Clean · 3 wears left",
				fmt.Sprintf(`href="/items/%s/edit"`, itemID),
				`aria-label="Favourite"`, `id="item-favourite"`,
				`aria-label="More actions"`, `aria-haspopup="menu"`, `role="menu"`, `@click.outside="open = false"`, `@keydown.escape.window="if (open) { open = false; trigger?.focus() }"`,
				`@item-more-open.window="trigger = $event.detail.trigger; open = true; $nextTick(() => $refs.firstAction.focus())"`, `x-ref="firstAction"`,
				fmt.Sprintf(`role="menuitem" hx-post="/items/%s/copies"`, itemID),
				fmt.Sprintf(`role="menuitem" hx-post="/items/%s/wishlist"`, itemID), "Add to wishlist",
				`@click="open = false; archive = true"`,
				fmt.Sprintf(`role="menuitem" hx-delete="/items/%s"`, itemID),
				`hx-confirm="Delete this item?"`,
				fmt.Sprintf(`hx-post="/items/%s/archive"`, itemID),
				`hx-ext="ignore:json-enc"`,
				`name="note"`,
				fmt.Sprintf(`href="/items/%s?tab=history"`, itemID),
			},
			missing: []string{"/unarchive", "Wear It Today", "Ask AI for care tips", "Remove", ">Mark washed<", fmt.Sprintf(`hx-delete="/items/%s/wears/`, itemID)},
		},
		{
			name:    "archived item offers unarchive in the menu",
			item:    service.Item{ID: itemID, Name: "Tee", Category: "Tops", Archived: true, Laundry: laundry},
			want:    []string{fmt.Sprintf(`role="menuitem" hx-post="/items/%s/unarchive"`, itemID), "Edit archive details", fmt.Sprintf(`hx-post="/items/%s/wishlist"`, itemID)},
			missing: []string{`>Archive</button>`, `id="laundry-status"`, `id="item-wash"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetail(tt.item, nil))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitItemDock(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Navy Overshirt", Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}}

	html := render(t, pages.ItemDetail(item, nil))

	start := strings.Index(html, `<div id="item-dock" role="group" aria-label="Actions"`)
	require.GreaterOrEqual(t, start, 0)
	dock := html[start : start+strings.Index(html[start:], `id="laundry-status"`)]
	assert.Contains(t, dock, "dock-above-tabs fixed inset-x-0")
	assert.Contains(t, dock, "md:static")
	assert.Regexp(t, `bg-primary text-ink shadow-btn[^"]*"[^>]*>Wear today</button>`, dock)
	assert.Contains(t, dock, `id="item-wash"`)
	assert.Regexp(t, fmt.Sprintf(`href="/outfits/new\?items=%s"[^>]*hidden[^"]*md:inline-flex[^"]*">\+ New outfit with this</a>`, itemID), dock)
	assert.Regexp(t, `@click.stop="\$dispatch\('item-more-open', \{ trigger: \$el \}\)" aria-label="More actions" aria-haspopup="menu" :aria-expanded="expanded.toString\(\)"[^>]*md:hidden[^"]*">⋯</button>`, dock)
	assert.Equal(t, 1, strings.Count(html, `role="menu" aria-label="More actions"`))
	assert.Contains(t, html, "pb-28 md:pb-0")
	assert.Contains(t, html, `<section aria-label="Outfits with this item" class="flex flex-col gap-2 empty:hidden md:hidden">`)
}

func TestUnitItemDetailTabs(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber"}

	tests := []struct {
		name   string
		page   templ.Component
		active string
		oob    bool
	}{
		{name: "overview by default", page: pages.ItemDetailPage(pages.ItemDetailInput{Item: item}), active: "Overview"},
		{name: "unknown tab falls back to overview", page: pages.ItemDetailPage(pages.ItemDetailInput{Item: item, Tab: "nope"}), active: "Overview"},
		{name: "old tab names fall back to overview", page: pages.ItemDetailPage(pages.ItemDetailInput{Item: item, Tab: "wear"}), active: "Overview"},
		{name: "history tab from query", page: pages.ItemDetailPage(pages.ItemDetailInput{Item: item, Tab: "history"}), active: "History"},
		{name: "tab swap re-renders the strip out of band", page: pages.ItemTabSwap(pages.ItemDetailInput{Item: item, Tab: "history"}), active: "History", oob: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page)
			start := strings.Index(html, `aria-label="Item sections"`)
			require.GreaterOrEqual(t, start, 0)
			nav := html[start : start+strings.Index(html[start:], "</nav>")]

			assert.Equal(t, 1, strings.Count(nav, "border-primary"))
			assert.Equal(t, 1, strings.Count(nav, `aria-current="page"`))
			assert.Regexp(t, fmt.Sprintf(`aria-current="page"[^>]*class="[^"]*border-primary text-foreground[^"]*"[^>]*>\s*%s\s*</a>`, regexp.QuoteMeta(tt.active)), nav)
			assert.NotContains(t, nav, ":class")
			assert.NotContains(t, nav, "x-data")
			assert.Equal(t, tt.oob, strings.Contains(html, `hx-swap-oob="true"`))
		})
	}
}

func TestUnitItemHistoryPanelKeepsMonth(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name  string
		month string
	}{
		{name: "recent weeks"},
		{name: "a month from the url", month: "2026-03"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemTabPanel(pages.ItemDetailInput{Item: service.Item{ID: itemID}, Tab: "history", Month: tt.month}))

			assert.Contains(t, html, fmt.Sprintf(`hx-get="/items/%s/wears"`, itemID))
			assert.Contains(t, html, `hx-include="#wear-grid-month" hx-disinherit="hx-include"`)
			assert.Contains(t, html, fmt.Sprintf(`id="wear-grid-month" name="month" value="%s"`, tt.month))
		})
	}
}

func TestUnitWearHistory(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

	tests := []struct {
		name    string
		events  []service.WearEvent
		month   time.Time
		want    []string
		missing []string
	}{
		{
			name:    "never worn shows only an empty state with a wear action",
			want:    []string{"Wear history", "Not worn yet", "Mark as worn today", fmt.Sprintf(`hx-post="/items/%s/wear"`, itemID)},
			missing: []string{`role="grid"`, "by month", "Worn once", "hx-delete"},
		},
		{
			name:   "calendar wear names the outfit and fills its day in the grid",
			events: []service.WearEvent{{WornOn: today, Source: service.WearSourceCalendar, OutfitName: "Saturday Market Run"}},
			want: []string{
				"Worn once · last on 16 Dec with Saturday Market Run",
				`role="grid"`,
				`aria-label="Wed 16 Dec, worn with Saturday Market Run, today"`,
				`href="/calendar?date=2026-12-16"`,
				"2026 by month",
				`id="wear-grid-month" name="month" value=""`,
			},
			missing: []string{"Not worn yet", "Mark as worn", "most often", "hx-delete"},
		},
		{
			name:   "a month loads that month into the grid",
			events: []service.WearEvent{{WornOn: day(time.March, 3)}},
			month:  day(time.March, 1),
			want:   []string{"March 2026", `value="2026-03"`, `aria-label="Tue 3 Mar, worn"`, "Back to recent weeks"},
		},
		{
			name:    "a wear from an earlier year shows the year",
			events:  []service.WearEvent{{WornOn: time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC), Source: service.WearSourceManual}},
			want:    []string{"Worn once · last on 20 Dec 2025"},
			missing: []string{"with "},
		},
		{
			name: "the weekday pattern moves into the caption above the grid",
			events: []service.WearEvent{
				{WornOn: day(time.December, 4)},
				{WornOn: day(time.November, 27)},
				{WornOn: day(time.November, 20)},
				{WornOn: day(time.November, 13)},
				{WornOn: day(time.November, 6)},
				{WornOn: day(time.October, 30)},
				{WornOn: day(time.December, 14), OutfitName: "Work"},
				{WornOn: day(time.October, 13)},
			},
			want:    []string{"Worn 8 times · last on 14 Dec with Work", "Mostly Fridays"},
			missing: []string{"most often", "streak"},
		},
		{
			name: "tallies occasions across wears, most first",
			events: []service.WearEvent{
				{WornOn: today, Occasions: []string{"Date", "Work"}},
				{WornOn: today.AddDate(0, 0, -1), Occasions: []string{"Work"}},
				{WornOn: today.AddDate(0, 0, -2)},
			},
			want: []string{"Worn for", "Work ×2", "Date ×1"},
		},
		{
			name:    "no occasions hides the tally",
			events:  []service.WearEvent{{WornOn: today}},
			missing: []string{"Worn for"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.WearHistory(pages.WearHistoryInput{ItemID: itemID, Events: tt.events, Today: today, Month: tt.month}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitItemCopiesWashBadge(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		laundry  service.Laundry
		wantWash int
	}{
		{name: "last allowed wear today stays fresh", laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2, LastWorn: today}, wantWash: 0},
		{name: "last allowed wear yesterday is due", laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2, LastWorn: today.AddDate(0, 0, -1)}, wantWash: 1},
		{name: "past the limit today is due", laundry: service.Laundry{WearsSinceWash: 3, Threshold: 2, LastWorn: today}, wantWash: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			worn := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Laundry: tt.laundry}
			spare := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Laundry: service.Laundry{Threshold: 2}}

			html := render(t, pages.ItemCopies(pages.ItemCopiesInput{Item: worn, Copies: []service.Item{worn, spare}, Today: today}))

			assert.Equal(t, tt.wantWash, strings.Count(html, "wash me!"))
			assert.Equal(t, 2-tt.wantWash, strings.Count(html, ">fresh<"))
		})
	}
}

func TestUnitItemDetailNoOldTilesOrRemoveLinks(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{
		ID:             itemID,
		Name:           "Tee",
		Category:       "Tops",
		Color:          "White",
		Size:           service.ItemSize{Main: &service.Size{System: service.SizeUK, Value: "M"}},
		AccessoryType:  "Watch",
		Laundry:        service.Laundry{WearsSinceWash: 2, Threshold: 5},
		Description:    "Soft cotton tee",
		WashingDetails: "Machine wash",
	}

	html := render(t, pages.ItemDetail(item, nil))
	for _, s := range []string{
		"Item Details",
		"Ask AI for care tips",
		"Outdoor layer",
		"Acquired",
		"Remove",
		fmt.Sprintf(`hx-delete="/items/%s/wears/`, itemID),
	} {
		assert.NotContains(t, html, s)
	}
	assert.Contains(t, html, "Soft cotton tee")
}
