package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitGapsPlacement(t *testing.T) {
	t.Parallel()

	collectionID := uuid.Must(uuid.NewV7())
	wholeWardrobe := `hx-get="/gaps" hx-trigger="load"`

	tests := []struct {
		name   string
		html   string
		loader string
		before string
		after  string
		title  string
	}{
		{
			name:   "wishlist above looking for",
			html:   render(t, pages.Wishlist(pages.WishlistView{Wants: []service.Want{{Kind: service.WantStyle, Name: "Boots"}}})),
			loader: wholeWardrobe, before: "Check a shop link", after: `id="wishlist-styles"`, title: "What to look for",
		},
		{
			name:   "collection page under the count panel, scoped to the collection",
			html:   render(t, pages.CollectionDetailPage(service.CollectionDetail{Collection: service.Collection{ID: collectionID, Name: "Capsule"}}, time.Time{})),
			loader: fmt.Sprintf(`hx-get="/gaps?collection_id=%s" hx-trigger="load"`, collectionID),
			before: "data-count-panel", after: "Build an outfit", title: "this collection doesn",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gaps := strings.Index(tt.html, tt.loader)
			assert.GreaterOrEqual(t, gaps, 0, "gaps loader")

			assert.Greater(t, gaps, strings.Index(tt.html, tt.before))
			assert.Less(t, gaps, strings.Index(tt.html, tt.after))
			assert.Contains(t, tt.html, tt.title)
		})
	}
}

func TestUnitGapCard(t *testing.T) {
	t.Parallel()

	ids := make([]uuid.UUID, 6)
	for i := range ids {
		ids[i] = uuid.Must(uuid.NewV7())
	}
	owned := map[uuid.UUID]service.Item{
		ids[0]: {ID: ids[0], Name: "White oxford", Category: "Tops", ImageURL: "/images/oxford.png"},
		ids[1]: {ID: ids[1], Name: "Grey tee", Category: "Tops"},
		ids[2]: {ID: ids[2], Name: "Brown loafers", Category: "Shoes", ImageURL: "/images/loafers.png"},
		ids[3]: {ID: ids[3], Name: "Navy knit", Category: "Tops", ImageURL: "/images/knit.png"},
	}
	navy := service.Gap{
		Key: "bottom:Navy:smart_casual", Slot: outfitformula.SlotBottom, Swatch: "Navy", Formality: "smart_casual",
		NewOutfits: 14, Name: "Navy bottoms · smart casual", AlsoIn: []string{"Grey", "Blue", "Black", "Beige", "Green"}, PairsWith: ids,
	}
	wanted := navy
	wanted.Wanted = true
	ranked := navy
	ranked.Reason = "Goes with every shirt you own."
	shoes := service.Gap{Key: "shoes::smart", Slot: outfitformula.SlotShoes, Formality: "smart", NewOutfits: 3, Name: "Smart shoes"}

	tests := []struct {
		name    string
		in      pages.GapRowInput
		want    []string
		notWant []string
	}{
		{
			name: "card with swatch tile, count, owned photos and chips",
			in:   pages.GapRowInput{Gap: navy, Owned: owned},
			want: []string{
				"bg-swatch-soft-navy", "👖", `data-gap-name`, `data-gap-outfits`, "+14 outfits",
				`aria-label="Makes 14 outfits with"`, "Makes 14 outfits with", `src="/images/oxford.png?w=`, `alt="White oxford"`,
				`aria-label="Grey tee"`, "👕", `src="/images/knit.png?w=`, "+2", "overflow-x-auto",
				`aria-label="Add Green bottoms · smart casual to your wishlist"`, "Add to wishlist", "w-full sm:w-auto",
			},
			notWant: []string{"more</button>", "✓ On your wishlist"},
		},
		{
			name:    "already wanted reads quietly",
			in:      pages.GapRowInput{Gap: wanted, Owned: owned},
			want:    []string{"✓ On your wishlist"},
			notWant: []string{">Add to wishlist<"},
		},
		{
			name: "AI reason is the one-line why on desktop",
			in:   pages.GapRowInput{Gap: ranked, Owned: owned},
			want: []string{"hidden truncate text-xs sm:block", "Goes with every shirt you own."},
		},
		{
			name:    "swatchless gap without pairs",
			in:      pages.GapRowInput{Gap: shoes},
			want:    []string{"👟", "bg-photo", "+3 outfits"},
			notWant: []string{"Makes", "Also works in", "bg-swatch-soft"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.GapRow(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitGapsRankButton(t *testing.T) {
	t.Parallel()

	rankedAt := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	rows := []service.Gap{{Key: "shoes::smart", Slot: outfitformula.SlotShoes, Formality: "smart", NewOutfits: 3, Name: "Smart shoes"}}

	tests := []struct {
		name    string
		in      pages.GapsSectionInput
		want    []string
		notWant []string
	}{
		{
			name: "idle uses AIButton with the disclosure",
			in:   pages.GapsSectionInput{Result: service.GapsResult{Gaps: rows}, AI: true},
			want: []string{"Rank with AI", `aria-label="What threads sends"`, `hx-post="/gaps/rank"`},
		},
		{
			name:    "running shows the pending state and polls",
			in:      pages.GapsSectionInput{Result: service.GapsResult{Gaps: rows, Ranking: service.GapRankingState{Running: true}}},
			want:    []string{"Ranking…", `aria-busy="true"`, `hx-trigger="every 2s"`},
			notWant: []string{"Rank with AI"},
		},
		{
			name: "failed offers a retry",
			in:   pages.GapsSectionInput{Result: service.GapsResult{Gaps: rows, Ranking: service.GapRankingState{Failed: "AI is down"}}, AI: true},
			want: []string{"AI is down", "Try again"},
		},
		{
			name: "stale offers a re-rank",
			in:   pages.GapsSectionInput{Result: service.GapsResult{Gaps: rows, Ranking: service.GapRankingState{Stale: true, RankedAt: &rankedAt}}, AI: true},
			want: []string{"AI ranking is out of date", "Re-rank"},
		},
		{
			name:    "ranked shows the badge",
			in:      pages.GapsSectionInput{Result: service.GapsResult{Gaps: rows, Ranking: service.GapRankingState{RankedAt: &rankedAt}}, AI: true},
			want:    []string{"Ranked for style"},
			notWant: []string{"Rank with AI"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.GapsSection(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitWishlistLookForScope(t *testing.T) {
	t.Parallel()

	collectionID := uuid.Must(uuid.NewV7())

	html := render(t, pages.Wishlist(pages.WishlistView{GapsCollectionID: &collectionID}))

	assert.Contains(t, html, `id="look-for"`)
	assert.Contains(t, html, fmt.Sprintf(`hx-get="/gaps?collection_id=%s" hx-trigger="load"`, collectionID))
}

func TestUnitWantFormPickers(t *testing.T) {
	t.Parallel()

	html := render(t, pages.WishlistNew())

	assert.Contains(t, html, "Colour (optional)")
	assert.Contains(t, html, `name="swatch" value="" checked`)
	assert.Contains(t, html, "Formality (optional)")
	assert.Contains(t, html, `name="formality" value="" checked`)
	assert.NotContains(t, html, `name="color_swatch"`)
}
