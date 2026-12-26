package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitSearchHandler_Search(t *testing.T) {
	t.Parallel()

	bomber := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber Jacket", Brand: "Arket", Category: "Outerwear"}
	leather := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Black Leather Jacket", Category: "Outerwear"}
	gig := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Gig Night", Items: []service.Item{leather}}
	twin := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber Jacket"}
	teeGroup := uuid.Must(uuid.NewV7())
	teeCopy := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee (copy)", Category: "Tops", GroupID: &teeGroup}
	teeAnchor := service.Item{ID: teeGroup, Name: "Tee", Category: "Tops", GroupID: &teeGroup}

	tests := []struct {
		name       string
		query      string
		items      []service.Item
		outfits    []service.Outfit
		itemsErr   error
		wantStatus int
		wantOrder  []string
		wantExact  []string
		wantInBody []string
	}{
		{
			name:       "blank query prompts without searching",
			query:      "   ",
			wantStatus: http.StatusOK,
			wantInBody: []string{"Type to search clothes and outfits, or jump to a page"},
		},
		{
			name:       "lists items then outfits",
			query:      "jacket",
			items:      []service.Item{leather, bomber},
			outfits:    []service.Outfit{gig},
			wantStatus: http.StatusOK,
			wantOrder:  []string{itemHref(leather), itemHref(bomber), outfitHref(gig)},
			wantInBody: []string{"Items", "Outfits", "Arket · Outerwear", "1 item"},
		},
		{
			name:       "exact name match is pinned first",
			query:      "  rust bomber JACKET ",
			items:      []service.Item{leather, bomber},
			wantStatus: http.StatusOK,
			wantOrder:  []string{itemHref(bomber), itemHref(leather)},
			wantExact:  []string{itemHref(bomber)},
			wantInBody: []string{"Best match"},
		},
		{
			name:       "copies group into a single result",
			query:      "tee",
			items:      []service.Item{teeCopy, teeAnchor},
			wantStatus: http.StatusOK,
			wantOrder:  []string{itemHref(teeAnchor)},
			wantExact:  []string{itemHref(teeAnchor)},
		},
		{
			name:       "item exact match comes before outfit with the same name",
			query:      "rust bomber jacket",
			items:      []service.Item{bomber},
			outfits:    []service.Outfit{twin},
			wantStatus: http.StatusOK,
			wantOrder:  []string{itemHref(bomber), outfitHref(twin)},
			wantExact:  []string{itemHref(bomber), outfitHref(twin)},
		},
		{
			name:       "pages and actions come before items",
			query:      "rep",
			items:      []service.Item{bomber},
			wantStatus: http.StatusOK,
			wantOrder:  []string{"/repairs", "/repairs", itemHref(bomber)},
			wantInBody: []string{"Go to", "Clothes at the tailor or cobbler", "Do", "Log a repair"},
		},
		{
			name:       "nothing found",
			query:      "zzz",
			wantStatus: http.StatusOK,
			wantInBody: []string{"Nothing matches"},
		},
		{
			name:       "item search failure",
			query:      "jacket",
			itemsErr:   assert.AnError,
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := mocks.NewMockItemSearcher(t)
			outfits := mocks.NewMockOutfitSearcher(t)
			q := strings.TrimSpace(tt.query)
			if q != "" {
				items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: q}).Return(tt.items, tt.itemsErr)
				if tt.itemsErr == nil {
					outfits.EXPECT().SearchOutfits(mock.Anything, q, int32(8)).Return(tt.outfits, nil)
				}
			}
			handler := handlers.NewSearchHandler(handlers.NewSearchHandlerInput{
				Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
				Items:   items,
				Outfits: outfits,
			})

			w := httptest.NewRecorder()
			target := "/search?q=" + url.QueryEscape(tt.query)
			handler.Search(w, authedRequest(t, http.MethodGet, target, nil, uuid.Must(uuid.NewV7())))

			require.Equal(t, tt.wantStatus, w.Code)
			body := w.Body.String()
			for _, s := range tt.wantInBody {
				assert.Contains(t, body, s)
			}
			assert.Equal(t, tt.wantOrder, resultHrefs(body, false))
			assert.Equal(t, tt.wantExact, resultHrefs(body, true))
		})
	}
}

func itemHref(item service.Item) string {
	return "/items/" + item.ID.String()
}

func outfitHref(outfit service.Outfit) string {
	return "/outfits/" + outfit.ID.String()
}

func resultHrefs(body string, exactOnly bool) []string {
	var hrefs []string
	for _, part := range strings.Split(body, "<a ")[1:] {
		if !strings.Contains(part, "data-search-result") {
			continue
		}
		if exactOnly && !strings.Contains(part, "data-exact") {
			continue
		}
		start := strings.Index(part, ` href="`) + len(` href="`)
		hrefs = append(hrefs, part[start:start+strings.Index(part[start:], `"`)])
	}
	return hrefs
}
