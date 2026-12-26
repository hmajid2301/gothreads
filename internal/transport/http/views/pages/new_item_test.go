package pages_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/pages"
)

func TestUnitNewItem(t *testing.T) {
	t.Parallel()

	html := render(t, pages.NewItem(pages.NewItemInput{}))

	tests := []struct {
		name    string
		want    []string
		missing []string
		match   []*regexp.Regexp
	}{
		{
			name: "heading and subtitle explain the one add page",
			want: []string{
				"Add to your wardrobe",
				"Add photos, shop links or both, as many as you like. AI fills in the details; you check each item after.",
			},
		},
		{
			name: "photo form posts every chosen file for analysis",
			want: []string{
				`hx-post="/items/upload"`,
				`hx-encoding="multipart/form-data"`,
				`hx-ext="ignore:json-enc"`,
				`name="remove_background"`,
				`value="1"`,
			},
			match: []*regexp.Regexp{
				regexp.MustCompile(`<input[^>]*id="new-item-photo"[^>]*type="file"[^>]*name="image"[^>]*multiple[^>]*required`),
			},
		},
		{
			name: "drop zone accepts several photos and drag and drop",
			want: []string{
				`for="new-item-photo"`,
				`@dragover.prevent`,
				`@drop.prevent`,
				"Drop photos or tap to choose",
				"JPG, PNG or WebP, up to 10MB each",
				"selectedFiles: []",
				"activeIndex: 0",
				`@change="pick($event.target.files)"`,
			},
		},
		{
			name: "selected photos show a preview strip and count overlay",
			want: []string{
				`x-show="selectedFiles.length > 1"`,
				`x-text="selectedFiles.length === 1 ? selectedFiles[0].name :`,
				"photos selected",
				"Chosen photo",
			},
		},
		{
			name: "camera stays a separate capture input",
			want: []string{
				`capture="environment"`,
				"Take photo",
				`$refs.fileInput.dispatchEvent(new Event('change'))`,
			},
		},
		{
			name: "one primary submit handles the chosen photos",
			want: []string{
				"Choose photos",
				`type="submit"`,
			},
		},
		{
			name: "links box queues up to ten shop links",
			want: []string{
				`hx-post="/items/from-link/batch"`,
				`hx-swap="none"`,
				`hx-ext="ignore:json-enc"`,
				`<textarea`,
				`name="urls"`,
				`placeholder="One per line, up to 10"`,
				"Fills in name, brand, price and photo",
				"Import",
				`@htmx:after-request="if ($event.detail.successful) $el.reset()"`,
			},
		},
		{
			name: "add by hand link reveals a minimal no-photo form",
			want: []string{
				`id="add-by-hand-link"`,
				"No photo?",
				"Add by hand",
				`@click.prevent="byHand = true"`,
				`byHand: false`,
				`id="by-hand-form"`,
				`hx-post="/items/by-hand"`,
				`hx-ext="ignore:json-enc"`,
				`x-show="byHand"`,
				`x-cloak`,
				`for="name"`,
				`id="name"`,
				`name="name"`,
				`for="category"`,
				`id="category"`,
				`name="category"`,
				`for="brand"`,
				`name="brand"`,
				`for="color"`,
				`name="color"`,
				"Add item",
				"Cancel",
				`@click.prevent="byHand = false"`,
			},
		},
		{
			name: "queue is rendered inline and polls itself",
			want: []string{
				`id="item-upload-queue-card"`,
				`hx-get="/items/new/queue"`,
				`hx-trigger="load"`,
				`hx-swap="outerHTML"`,
			},
		},
		{
			name:    "the old AI Analyse and Quick Add choice is gone",
			missing: []string{"AI Analyse", "Quick Add", `hx-post="/items/manual"`, "Save the photo now and fill in the details later."},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			for _, re := range tt.match {
				assert.Regexp(t, re, html)
			}
		})
	}
}

func TestUnitNewItemShareTargetPrefill(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		urls string
	}{
		{
			name: "shared url renders inside the links textarea",
			urls: "https://shop.example/shirt",
		},
		{
			name: "multiple lines stay intact",
			urls: "https://shop.example/one\nhttps://shop.example/two",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.NewItem(pages.NewItemInput{ImportURLs: tt.urls}))

			assert.Contains(t, html, ">"+tt.urls+"</textarea>")
		})
	}
}

func TestUnitNewItemSharedPhotosLanding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		shared bool
		want   string
	}{
		{name: "shared photos put the upload feed first on mobile", shared: true, want: `id="new-item-uploads" class="order-first @3xl:order-none @3xl:col-span-1"`},
		{name: "a plain visit keeps the feed in the side column", shared: false, want: `id="new-item-uploads" class="@3xl:col-span-1"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.NewItem(pages.NewItemInput{Shared: tt.shared}))

			assert.Contains(t, html, tt.want)
			assert.Contains(t, html, `id="item-upload-queue-card"`)
		})
	}
}
