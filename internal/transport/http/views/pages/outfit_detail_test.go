package pages_test

import (
	"html"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitDetailHeadToToe(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Bomber", Category: "Outerwear"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Flannel", Category: "Tops"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Slip Dress", Category: "Dresses"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Sneakers", Category: "Shoes"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Beanie", Category: "Accessories"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Scarf", Category: "Accessories"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Watch", Category: "Accessories"},
	}

	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		missing []string
	}{
		{
			name:   "every item renders in the layout with no +N tile",
			outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Layers", Items: items},
			want: []string{
				`href="/items/` + items[0].ID.String() + `"`,
				`href="/items/` + items[7].ID.String() + `"`,
				">Bomber<", ">Flannel<", ">Slip Dress<", ">Jeans<", ">Sneakers<", ">Beanie<", ">Scarf<", ">Watch<",
			},
			missing: []string{"+5"},
		},
		{
			name:   "cover photo and layout both render with plan a day",
			outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Cover Fit", Cover: "/images/cover.jpg", Items: items[:3]},
			want: []string{
				`src="/images/cover.jpg?w=480"`,
				`href="/items/` + items[0].ID.String() + `"`,
				`<span class="max-md:sr-only">Plan a day</span>`,
				`type="date"`,
				`x-model="planDate"`,
				`hx-post="/calendar/entries"`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: tt.outfit, Today: today}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitDetailActions(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	id := uuid.Must(uuid.NewV7())
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops", Laundry: service.Laundry{Threshold: 1, WearsSinceWash: 1}}
	poncho := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Cream Knit Poncho", Category: "Outerwear", OuterwearType: "Poncho"}
	washing := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", InWash: true}
	worn := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: id, Status: service.OutfitDayWorn}
	planned := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, 5), OutfitID: id, Status: service.OutfitDayPlanned, Items: []service.Item{tee, washing}}
	plannedToday := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: id, Status: service.OutfitDayPlanned}

	tests := []struct {
		name    string
		in      pages.OutfitDetailInput
		want    []string
		missing []string
	}{
		{
			name: "toolbar holds edit, favourite, share and more in order",
			in:   pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, Name: "Airport"}, Today: today},
			want: []string{
				`role="group" aria-label="Outfit actions"`,
				`href="/outfits/` + id.String() + `/edit" aria-label="Edit outfit"`,
				`id="outfit-favourite"`,
				`aria-label="Share"`,
				`aria-label="More actions"`,
				`role="menu" aria-label="More actions"`,
			},
		},
		{
			name:    "draft toolbar has no share",
			in:      pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, IsDraft: true}, Today: today},
			want:    []string{`aria-label="Edit outfit"`, `id="outfit-favourite"`, `aria-label="More actions"`},
			missing: []string{`aria-label="Share"`},
		},
		{
			name: "status line under the title, then wear today as the primary and plan beside it",
			in:   pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, Name: "Airport", Items: []service.Item{tee, poncho}}, Today: today},
			want: []string{
				">Airport</h1>",
				`<p class="font-semibold">Never worn · 2 pieces · all clean except 1</p>`,
				`id="outfit-wear-actions" role="group" aria-label="Wear this outfit"`,
				"dock-above-tabs fixed inset-x-0",
				"md:static",
				`hx-put="/calendar/days/2026-12-26"`,
				"bg-primary text-ink",
				"Wear today",
				`<span class="max-md:sr-only">Plan a day</span>`,
			},
			missing: []string{"Edit outfit</a>", "bg-secondary text-ink rounded-2xl", `id="outfit-nudge"`},
		},
		{
			name: "rain nudge sits under the actions",
			in:   pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, Name: "Airport", Items: []service.Item{tee, poncho}}, Today: today, Weather: &service.Weather{Code: 63, TempMax: 8}},
			want: []string{`id="outfit-wear-actions"`, `<p id="outfit-nudge" class="text-muted-foreground text-sm">🌧️ 8° today: the Cream Knit Poncho will get wet`}, missing: []string{"swap it"},
		},
		{
			name: "worn today shows the receipt with undo and add a photo as the primary",
			in:   pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, Name: "Airport", Items: []service.Item{washing}}, Today: today, Entries: []service.OutfitDay{worn}},
			want: []string{
				`id="outfit-wear" x-data=`,
				`hx-select="#outfit-wear" hx-swap="outerHTML" hx-trigger="calendar-day-changed from:body"`,
				`class="bg-secondary text-ink`,
				"<span>✓ Worn today</span>",
				`hx-delete="/calendar/days/2026-12-26/entries/` + worn.ID.String() + `/worn"`,
				">Undo</button>",
				`hx-post="/outfits/` + id.String() + `/photos"`,
				`hx-target="#outfit-photos"`,
				"bg-primary text-ink",
				"📷 Add a photo",
				`type="file" name="image"`,
			},
			missing: []string{"Wear today", "Plan a day", `id="outfit-nudge"`},
		},
		{
			name: "planned later offers move and wear today instead",
			in:   pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, Name: "Airport", Items: []service.Item{tee}}, Today: today, Entries: []service.OutfitDay{planned}},
			want: []string{
				"📅 Thu 31 Dec · Move",
				`hx-post="/outfits/` + id.String() + `/plan/move"`,
				`hx-vals="{&#34;date&#34;:&#34;2026-12-26&#34;,&#34;entry_id&#34;:&#34;` + planned.ID.String() + `&#34;,&#34;from&#34;:&#34;2026-12-31&#34;}"`,
				"bg-primary text-ink",
				"Wear today instead",
				`aria-label="Move to date"`,
				`hx-post="/outfits/` + id.String() + `/plan/move"`,
				">Move</button>",
			},
			missing: []string{"Plan a day", `hx-post="/calendar/entries"`},
		},
		{
			name: "planned today confirms the plan",
			in:   pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, Name: "Airport", Items: []service.Item{tee}}, Today: today, Entries: []service.OutfitDay{plannedToday}},
			want: []string{
				"📅 Today · Move",
				`hx-post="/calendar/days/2026-12-26/entries/` + plannedToday.ID.String() + `/worn"`,
				"Wear today",
			},
			missing: []string{"Wear today instead"},
		},
		{
			name: "a planned outfit with a piece in the wash swaps it for that day",
			in:   pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, Name: "Airport", Items: []service.Item{tee, washing}}, Today: today, Entries: []service.OutfitDay{planned}},
			want: []string{
				"Wear today instead",
				`<p id="outfit-nudge" class="text-muted-foreground text-sm">🧺 Oxford Shirt is in the wash · <button type="button" id="outfit-swap"`,
				`hx-get="/calendar/entries/` + planned.ID.String() + `/swap?date=2026-12-31&amp;item=` + washing.ID.String() + `"`,
				`hx-target="#day-editor"`,
				">swap it</button>",
				`<div id="day-editor"`,
			},
		},
		{
			name: "a piece in the wash keeps wear today and links a swap",
			in:   pages.OutfitDetailInput{Outfit: service.Outfit{ID: id, Name: "Airport", Items: []service.Item{tee, washing}}, Today: today},
			want: []string{
				`hx-put="/calendar/days/2026-12-26"`,
				"Wear today",
				"Plan a day",
				`🧺 Oxford Shirt is in the wash · <a href="/outfits/` + id.String() + `/edit"`,
				">swap it</a>",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(tt.in))

			at := 0
			for _, s := range tt.want {
				i := strings.Index(html[at:], s)
				require.GreaterOrEqual(t, i, 0, "missing or out of order: %s", s)
				at += i + len(s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.LessOrEqual(t, strings.Count(html, "Wear today"), 1, "at most one Wear today on the page")
		})
	}
}

func TestUnitOutfitDetailOptsOutOfHtmxHistory(t *testing.T) {
	t.Parallel()

	html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend"}, Today: time.Now().UTC()}))

	assert.Contains(t, html, `<div hx-history="false" x-data=`)
}

func TestUnitOutfitDetailShareLinks(t *testing.T) {
	t.Parallel()

	link := service.ShareLink{ID: uuid.Must(uuid.NewV7()), Token: "tok123", OutfitName: "Weekend", CreatedAt: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)}
	rows := []pages.ShareLinkView{{Link: link, URL: "https://threads.example/s/tok123"}}

	tests := []struct {
		name        string
		draft       bool
		rows        []pages.ShareLinkView
		wantSection bool
		wantRows    int
		wantData    string
	}{
		{name: "lists links at the bottom", rows: rows, wantSection: true, wantRows: 1, wantData: `x-data="{ shareOpen: false, hasLinks: true, lightbox: null }"`},
		{name: "keeps an empty section ready for the first link", wantSection: true, wantData: `x-data="{ shareOpen: false, hasLinks: false, lightbox: null }"`},
		{name: "draft has no section", draft: true, rows: rows},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			outfit := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend", IsDraft: tt.draft}
			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: outfit, Today: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), ShareRows: tt.rows}))

			assert.Equal(t, tt.wantSection, strings.Contains(html, `<h2 id="outfit-share-links-heading"`))
			assert.Equal(t, tt.wantRows, strings.Count(html, "https://threads.example/s/tok123"))
			if !tt.wantSection {
				return
			}
			assert.Equal(t, 1, strings.Count(html, `id="share-links"`), "only the page lists links")
			assert.Less(t, strings.Index(html, "You in this"), strings.Index(html, "Shared links"), "section sits below You in this")
			assert.Contains(t, html, tt.wantData)
			assert.Contains(t, html, `@htmx:after-request="if ($refs.shareLinks) hasLinks = $refs.shareLinks.children.length > 0"`)
			assert.Contains(t, html, `<section aria-labelledby="outfit-share-links-heading" x-show="hasLinks" x-cloak>`)
			assert.Contains(t, html, `<ul id="share-links" x-ref="shareLinks"`)
			assert.Contains(t, html, `<p x-show="hasLinks" x-cloak class="text-muted-foreground text-sm">Your links are listed at the bottom of this page.</p>`)
			assert.NotContains(t, html, "has-share-links")
			assert.Contains(t, html, `@share-link-created.window="shareOpen = false; navigator.clipboard.writeText($event.detail.url)`)
			assert.Contains(t, html, `hx-post="/sharing/links" hx-swap="none"`)
		})
	}
}

func TestUnitOutfitDetailReceiptCodes(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	past := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	future := time.Now().AddDate(1, 0, 0)
	active := pages.ShareLinkView{Link: service.ShareLink{Token: "tok123", CreatedAt: today, ExpiresAt: &future}, URL: "https://threads.example/s/tok123"}
	expired := pages.ShareLinkView{Link: service.ShareLink{Token: "old", CreatedAt: today, ExpiresAt: &past}, URL: "https://threads.example/s/old"}

	tests := []struct {
		name   string
		rows   []pages.ShareLinkView
		wantQR bool
	}{
		{name: "barcode only without a share link"},
		{name: "qr with an active share link", rows: []pages.ShareLinkView{active}, wantQR: true},
		{name: "no qr when every link has expired", rows: []pages.ShareLinkView{expired}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			outfit := service.Outfit{ID: uuid.Must(uuid.FromString("0198a3bf-7f3a-7c21-9d4e-1a2b7f3a9c21")), Name: "Weekend"}
			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: outfit, Today: today, ShareRows: tt.rows}))

			receipt := html[strings.Index(html, `id="outfit-receipt"`):]
			assert.Contains(t, receipt, `<svg id="receipt-barcode" role="img" aria-label="Barcode OUT-7F3A9C21"`)
			assert.Contains(t, receipt, ">OUT-7F3A9C21</figcaption>")
			assert.Equal(t, 46, strings.Count(receipt[:strings.Index(receipt, "</svg>")], "<rect "), "3 bars in each of 14 symbols plus 4 in the stop")
			assert.Equal(t, tt.wantQR, strings.Contains(receipt, `<svg id="receipt-qr" role="img" aria-label="QR code to the shared outfit"`))
			assert.Equal(t, tt.wantQR, strings.Contains(receipt, "scan me"))
		})
	}
}

func TestUnitOutfitDetailPhotoLightbox(t *testing.T) {
	t.Parallel()

	photo := service.OutfitPhoto{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/outfit-photos/me.png"}
	tests := []struct {
		name    string
		outfit  service.Outfit
		buttons int
	}{
		{name: "cover and you in this open full size", outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend", Cover: photo.ImageURL, Photos: []service.OutfitPhoto{photo}}, buttons: 2},
		{name: "lightbox ready before the first photo is uploaded", outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: tt.outfit, Today: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)}))

			noPhoto := strings.Index(html, `id="outfit-no-photo"`)
			wearHistory := strings.Index(html, `aria-label="Wear history"`)
			assert.Greater(t, noPhoto, strings.Index(html, `id="outfit-panel-stack"`))
			assert.Less(t, noPhoto, wearHistory)
			assert.Greater(t, strings.Index(html, `id="outfit-photos"`), wearHistory)
			assert.NotContains(t, html, `id="outfit-no-photo" hx-swap-oob`)
			assert.Equal(t, tt.buttons == 0, strings.Contains(html, `id="outfit-gopher"`))
			assert.Equal(t, tt.buttons, strings.Count(html, `aria-label="View full size photo"`))
			assert.Equal(t, tt.buttons, strings.Count(html, `data-full="/images/outfit-photos/me.png"`))
			assert.NotContains(t, html, `src="/images/outfit-photos/me.png"`, "full size never loads up front")
			assert.Contains(t, html, `@keydown.escape.window="lightbox = null"`)
			assert.Contains(t, html, `<div x-show="lightbox" x-cloak`)
			assert.Contains(t, html, `:src="lightbox?.src"`)
			if tt.buttons > 0 {
				assert.Contains(t, html, `src="/images/outfit-photos/me.png?w=480" alt="Weekend" loading="lazy" decoding="async"`)
				assert.Contains(t, html, `@click="lightbox = { src: $el.dataset.full, alt: $el.dataset.alt, label: &#39;Outfit photo&#39; }"`)
			}
		})
	}
}

func TestUnitOutfitDetailWearCalendar(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		missing []string
	}{
		{
			name: "worn outfit links each day to the calendar",
			outfit: service.Outfit{
				ID: uuid.Must(uuid.NewV7()), Name: "Work", WornCount: 2, LastWorn: today,
				WornDates: []time.Time{today, today},
			},
			want: []string{
				"Wear history",
				`href="/calendar?date=` + today.Format(time.DateOnly) + `"`,
				`aria-label="Worn 2× on ` + today.Format("2 Jan 2006") + `"`,
				"Last 12 months · worn 2× · last worn " + today.Format("2 Jan 2006"),
			},
			missing: []string{"Not worn yet"},
		},
		{
			name:   "ratings section offers both sources",
			outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Rated", ManualRating: new(8)},
			want:   []string{"Ratings", "Your rating: ", "Rate it yourself", `id="manual-outfit-rating"`, `<span class="text-lg font-bold">8</span>`, `id="outfit-rating-panel"`},
		},
		{
			name:    "never worn outfit",
			outfit:  service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "New"},
			want:    []string{"Wear history", "Not worn yet"},
			missing: []string{"ring-1 ring-ink", "Less"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: tt.outfit, Today: today}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitDetailViews(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops", WearCount: 4, Price: &service.Money{Minor: 2000, Currency: "GBP"}}

	tests := []struct {
		name string
		key  string
		want []string
	}{
		{name: "flat lay", key: "lay", want: []string{`id="outfit-layout"`}},
		{name: "trading card", key: "card", want: []string{`id="outfit-card"`, ">Per wear</dt>", ">£5.00/wear</dd>"}},
		{name: "receipt", key: "receipt", want: []string{`id="outfit-receipt"`, "GO THREADS"}},
		{name: "head to toe", key: "stack", want: []string{`id="outfit-stack"`, ">top</span>"}},
	}

	html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Basics", WornCount: 1, Items: []service.Item{tee}}, Today: today}))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, html, `id="outfit-tab-`+tt.key+`"`)
			assert.Contains(t, html, `x-show="view === '`+tt.key+`'"`)
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitDetailViewTabs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		key  string
		next string
		prev string
	}{
		{key: "lay", next: "card", prev: "stack"},
		{key: "card", next: "receipt", prev: "lay"},
		{key: "receipt", next: "stack", prev: "card"},
		{key: "stack", next: "lay", prev: "receipt"},
	}

	page := html.UnescapeString(render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Basics"}, Today: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)})))

	assert.Contains(t, page, `<div id="outfit" role="tablist" aria-label="Outfit views"`)
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()

			start := strings.Index(page, `id="outfit-tab-`+tt.key+`"`)
			require.GreaterOrEqual(t, start, 0)
			tab := page[start : start+strings.Index(page[start:], ">")]

			for _, s := range []string{
				`aria-controls="outfit-panel-` + tt.key + `"`,
				`:aria-selected="(view === '` + tt.key + `').toString()"`,
				`:tabindex="view === '` + tt.key + `' ? 0 : -1"`,
				"aria-selected:border-primary aria-selected:text-foreground",
				`@keydown.right.prevent="view = '` + tt.next + `'; $refs.tab_` + tt.next + `.focus()"`,
				`@keydown.left.prevent="view = '` + tt.prev + `'; $refs.tab_` + tt.prev + `.focus()"`,
			} {
				assert.Contains(t, tab, s)
			}
		})
	}
}

func TestUnitOutfitDetailFlatLay(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	shoes := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Derbies", Category: "Shoes", ImageURL: "/images/derbies.png"}
	trousers := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Pleated Trousers", Category: "Bottoms", ColorSwatch: "Grey"}
	jacket := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chore Jacket", Category: "Outerwear", ImageURL: "/images/chore.png"}

	tests := []struct {
		name    string
		items   []service.Item
		want    []string
		missing []string
	}{
		{
			name:  "pieces lie flat in an even grid, top layer first",
			items: []service.Item{shoes, trousers, jacket},
			want: []string{
				`<ul class="mt-4 grid grid-cols-2 gap-4 sm:grid-cols-3">`,
				`href="/items/` + jacket.ID.String() + `"`, `src="/images/chore.png?w=480"`, ">Chore Jacket</span>",
				`href="/items/` + trousers.ID.String() + `"`, "bg-swatch-soft-grey", ">Pleated Trousers</span>",
				`href="/items/` + shoes.ID.String() + `"`, `src="/images/derbies.png?w=480"`, ">Derbies</span>",
			},
		},
		{
			name:    "an empty outfit says so in both views",
			want:    []string{">No pieces yet</p>", ">No pieces yet</p>"},
			missing: []string{"🧺", `id="outfit-layout"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Workwear", Items: tt.items}, Today: today}))

			at := 0
			for _, s := range tt.want {
				i := strings.Index(html[at:], s)
				require.GreaterOrEqual(t, i, 0, "missing or out of order: %s", s)
				at += i + len(s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitDetailStack(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	piece := func(name, category, accessory string) service.Item {
		return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category, AccessoryType: accessory}
	}

	tests := []struct {
		name  string
		items []service.Item
		want  []string
	}{
		{
			name: "pieces ordered head to toe",
			items: []service.Item{
				piece("Sneakers", "Shoes", ""),
				piece("Watch", "Accessories", "Watch"),
				piece("Jeans", "Bottoms", ""),
				piece("Tee", "Tops", ""),
				piece("Cap", "Accessories", "Hat"),
				piece("Bomber", "Outerwear", ""),
				piece("Socks", "Accessories", "Socks"),
			},
			want: []string{
				`aria-label="Cap"`, ">head</span>",
				`aria-label="Bomber"`, ">outer layer</span>",
				`aria-label="Tee"`, ">top</span>",
				`aria-label="Jeans"`, ">legs</span>",
				`aria-label="Socks"`, ">socks</span>",
				`aria-label="Sneakers"`, ">feet</span>",
				`aria-label="Watch"`, ">extra</span>",
			},
		},
		{
			name:  "dress keeps its own slot name",
			items: []service.Item{piece("Slip", "Dresses", "")},
			want:  []string{`aria-label="Slip"`, ">dress</span>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Layers", Items: tt.items}, Today: today}))

			stack := html[strings.Index(html, `id="outfit-stack"`):]
			at := 0
			for _, s := range tt.want {
				i := strings.Index(stack[at:], s)
				require.GreaterOrEqual(t, i, 0, "missing or out of order: %s", s)
				at += i + len(s)
			}
		})
	}
}

func TestUnitOutfitDetailReceipt(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Bomber", Category: "Outerwear", WearCount: 10, Price: gbp(9000)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops", WearCount: 20, Price: gbp(1000)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Cap", Category: "Accessories", WearCount: 3},
	}

	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		missing []string
	}{
		{
			name:   "worn outfit with prices",
			outfit: service.Outfit{Name: "Bomber Day", Items: items, WornCount: 3, LastWorn: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)},
			want: []string{
				"WORN ✓",
				"Last worn Thu 24 Dec 2026",
				">£90 · worn 10×</small>", ">£9.00</span>",
				">£10 · worn 20×</small>", ">£0.50</span>",
				">— · worn 3×</small>", ">—</span>",
				"<dt>OUTFIT COST</dt><dd class=\"font-mono\">£100</dd>",
				"<dt>COST PER WEAR</dt><dd class=\"font-mono\">£9.50</dd>",
				"2 of 3 pieces priced",
				"Thanks for re-wearing ♻ · worn 3×",
			},
		},
		{
			name:    "never worn and unpriced",
			outfit:  service.Outfit{Name: "New", Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}}},
			want:    []string{"Not worn yet", "<dt>OUTFIT COST</dt><dd class=\"font-mono\">—</dd>", "0 of 1 pieces priced", "Wear it to start the count"},
			missing: []string{"WORN ✓"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.outfit.ID = uuid.Must(uuid.NewV7())
			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: tt.outfit, Today: today}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitDetailSavedState(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	id := uuid.Must(uuid.NewV7())
	saveURL := `hx-post="/outfits/` + id.String() + `/save"`
	unsaveURL := `hx-post="/outfits/` + id.String() + `/unsave"`
	deleteURL := `hx-delete="/outfits/` + id.String() + `"`

	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		missing []string
	}{
		{
			name:    "an unsaved outfit offers Save outfit with its name filled in",
			outfit:  service.Outfit{ID: id, Name: "Grey Tee + Chinos", Unsaved: true, WornCount: 2},
			want:    []string{saveURL, `name="name" value="Grey Tee + Chinos"`, "Not in your saved outfits."},
			missing: []string{unsaveURL, deleteURL},
		},
		{
			name:    "a saved outfit you wore is removed from saved instead of deleted",
			outfit:  service.Outfit{ID: id, Name: "Airport", WornCount: 3},
			want:    []string{unsaveURL, ">Remove from saved<"},
			missing: []string{saveURL, deleteURL},
		},
		{
			name:    "a saved outfit never worn can be deleted",
			outfit:  service.Outfit{ID: id, Name: "Airport"},
			want:    []string{deleteURL},
			missing: []string{saveURL, unsaveURL},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: tt.outfit, Today: today}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
