package pages_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/pages"
)

func TestUnitNewItemDropZone(t *testing.T) {
	t.Parallel()

	html := render(t, pages.NewItem())

	tests := []struct {
		name    string
		want    []string
		missing []string
		match   *regexp.Regexp
	}{
		{
			name: "drop zone is a label for the photo input",
			want: []string{`for="new-item-photo"`, `@dragover.prevent="over = true"`, `@drop.prevent="over = false; pick($event.dataTransfer.files)"`, "Drop a photo here or click to choose"},
		},
		{
			name:  "the real input stays in the form for validation",
			match: regexp.MustCompile(`<input id="new-item-photo"[^>]*class="sr-only"[^>]*@change="pick\(\$event\.target\.files\)"`),
		},
		{
			name: "chosen photo previews before upload",
			want: []string{`x-show="preview"`, `:src="preview"`, "x-cloak"},
		},
		{
			name: "camera stays a separate button",
			want: []string{`capture="environment"`, "Take photo", `@change="pick($event.target.files)"`},
		},
		{
			name: "each button says what it does",
			want: []string{"AI fills in the name, category, colour and more.", "Save the photo now and fill in the details later."},
		},
		{
			name:  "action buttons stay on one row at phone width",
			match: regexp.MustCompile(`<a href="/wardrobe" class="[^"]*\bpx-3\b[^"]*\bsm:px-5\b[^"]*">\s*Cancel`),
		},
		{
			name: "spinner walks through each step",
			want: []string{"Removing the background…", "AI is tagging your item…", "This usually takes 10 to 30 seconds.", `aria-live="polite"`},
		},
		{
			name:    "form reset clears the preview",
			want:    []string{`@htmx:after-request="$el.reset(); preview = ''"`},
			missing: []string{"hx-on::after-request"},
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
			if tt.match != nil {
				assert.Regexp(t, tt.match, html)
			}
		})
	}
}
