package pages_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitBuilderAutosave(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	outfit := &service.Outfit{ID: id, Name: "Office"}

	tests := []struct {
		name    string
		input   pages.OutfitBuilderInput
		want    []string
		notWant []string
	}{
		{
			name:  "new builder creates a draft on first change",
			input: pages.OutfitBuilderInput{},
			want: []string{
				`id="draft-autosave"`,
				`hx-post="/outfits/drafts"`,
				`hx-trigger="draft-change from:closest form delay:1500ms"`,
				`hx-post="/outfits"`,
				`id="draft-status"`,
			},
			notWant: []string{"/draft\""},
		},
		{
			name:  "draft builder autosaves and publishes",
			input: pages.OutfitBuilderInput{Outfit: outfit, Draft: true},
			want: []string{
				fmt.Sprintf(`hx-put="/outfits/%s/draft"`, id),
				`hx-trigger="draft-change from:closest form delay:1500ms"`,
				fmt.Sprintf(`hx-post="/outfits/%s/publish"`, id),
				"Save Outfit",
				`href="/outfits?tab=drafts"`,
			},
			notWant: []string{`hx-post="/outfits/drafts"`, fmt.Sprintf(`hx-put="/outfits/%s"`, id)},
		},
		{
			name:  "finished outfit never autosaves",
			input: pages.OutfitBuilderInput{Outfit: outfit},
			want:  []string{fmt.Sprintf(`hx-put="/outfits/%s"`, id), "Save Changes"},
			notWant: []string{
				`id="draft-autosave"`,
				"draft-change",
				"/draft\"",
				"/publish",
				`hx-post="/outfits/drafts"`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(tt.input))
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, html, w)
			}
		})
	}
}

func TestUnitDraftCreated(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7()).String()
	html := render(t, pages.DraftCreated(id))

	for _, w := range []string{
		fmt.Sprintf(`hx-put="/outfits/%s/draft"`, id),
		fmt.Sprintf(`hx-post="/outfits/%s/publish"`, id),
		`id="builder-submit"`,
		`id="builder-submit-mobile"`,
		`id="draft-status"`,
		">Saved<",
	} {
		assert.Contains(t, html, w)
	}
	assert.Equal(t, 5, countOOB(html))
	assert.Contains(t, html, fmt.Sprintf(`hx-post="/outfits/%s/add-item/link"`, id))
}

func TestUnitOutfitDraftsPage(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	tests := []struct {
		name    string
		drafts  []service.Outfit
		want    []string
		notWant []string
	}{
		{
			name:   "lists untitled drafts with delete",
			drafts: []service.Outfit{{ID: id, IsDraft: true}},
			want: []string{
				"Untitled draft",
				fmt.Sprintf(`href="/outfits/%s/edit"`, id),
				fmt.Sprintf(`hx-delete="/outfits/%s/draft"`, id),
				`href="/outfits?tab=drafts" aria-current="page"`,
				">Draft<",
			},
		},
		{
			name:    "named draft keeps its name",
			drafts:  []service.Outfit{{ID: id, Name: "Gym", IsDraft: true}},
			want:    []string{">Gym<"},
			notWant: []string{"Untitled draft"},
		},
		{
			name: "empty state",
			want: []string{"No drafts"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDrafts(tt.drafts, ""))
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, html, w)
			}
		})
	}
}

func TestUnitOutfitDetailDraft(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		outfit    service.Outfit
		wantShare bool
		want      string
	}{
		{name: "finished outfit can be shared", outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Office"}, wantShare: true, want: ">Office<"},
		{name: "draft outfit hides share", outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), IsDraft: true}, want: "Untitled draft"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: tt.outfit, Today: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)}))
			assert.Contains(t, html, tt.want)
			if tt.wantShare {
				assert.Contains(t, html, `>Share<`)
			} else {
				assert.NotContains(t, html, `>Share<`)
			}
		})
	}
}

func countOOB(html string) int {
	return strings.Count(html, `hx-swap-oob="true"`)
}

func TestUnitOutfitBuilderAddMissingItem(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	forms := []string{
		fmt.Sprintf(`hx-post="/outfits/%s/add-item/link"`, id),
		fmt.Sprintf(`hx-post="/outfits/%s/add-item/photo"`, id),
		`:hx-target="'#' + pickedIds[addCat]"`,
		`hx-encoding="multipart/form-data"`,
		`name="image"`,
		`name="url"`,
		"Add to outfit",
	}
	shared := []string{
		"Missing something?",
		"+ Add item",
		"Add a missing item",
		"Goes in",
		"🔗 Shop link",
		"📷 Photo",
		`x-show="addOpen"`,
		`@click="startAdd(&#39;Shoes&#39;)"`,
		"New from link or photo",
		`id="builder-row-shoes-picked"`,
	}
	tests := []struct {
		name    string
		input   pages.OutfitBuilderInput
		want    []string
		notWant []string
	}{
		{
			name:    "new builder explains a draft is needed first",
			input:   pages.OutfitBuilderInput{},
			want:    append([]string{`id="builder-add-item-forms"`, "Pick an item first"}, shared...),
			notWant: []string{"/add-item/link", "Not in wardrobe?"},
		},
		{
			name:    "draft builder posts link and photo to the outfit",
			input:   pages.OutfitBuilderInput{Outfit: &service.Outfit{ID: id}, Draft: true},
			want:    append(slices.Clone(forms), shared...),
			notWant: []string{"Pick an item first", "Not in wardrobe?"},
		},
		{
			name:    "saved outfit can add missing items too",
			input:   pages.OutfitBuilderInput{Outfit: &service.Outfit{ID: id}},
			want:    append(slices.Clone(forms), shared...),
			notWant: []string{"Pick an item first", "Not in wardrobe?"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(tt.input))
			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, html, w)
			}
			assert.Equal(t, 1, strings.Count(html, "Missing something?"))
			for _, tag := range strings.Split(html, "<")[1:] {
				if strings.Contains(tag, "x-show=") {
					assert.Contains(t, tag, "x-cloak", "x-show without x-cloak: <%s", tag[:min(len(tag), 120)])
				}
			}
		})
	}
}
