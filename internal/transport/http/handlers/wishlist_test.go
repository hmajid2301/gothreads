package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/handlers"
	handlermocks "gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWishlistHandler(t *testing.T) {
	for _, tt := range []struct{ name, body string }{
		{"blank name", `{"kind":"style","name":"  "}`},
		{"missing exact URL", `{"kind":"product","name":"Loafers"}`},
		{"non-web URL", `{"kind":"style","name":"Loafers","url":"javascript:alert(1)"}`},
		{"credential-bearing URL", `{"kind":"product","name":"Loafers","url":"https://user:pass@shop.example/shoes"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := wishlistHandlerForTest(mocks.NewMockWishlistStore(t), nil)
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist", strings.NewReader(tt.body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()
			h.Create(w, r)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Contains(t, w.Body.String(), `role="alert"`)
		})
	}
	t.Run("native form error links back", func(t *testing.T) {
		h := wishlistHandlerForTest(mocks.NewMockWishlistStore(t), nil)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist", strings.NewReader("kind=product&name=Loafers"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.Create(w, r)
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Contains(t, w.Body.String(), `href="/wishlist"`)
		require.Contains(t, w.Body.String(), "Back to Wishlist")
	})
	t.Run("groups entries and preserves quote on failure", func(t *testing.T) {
		store := mocks.NewMockWishlistStore(t)
		reader := handlermocks.NewMockProductScraper(t)
		h := wishlistHandlerForTest(store, reader)
		key := service.WantLinkKey{WantID: uuid.Must(uuid.NewV7()), LinkID: uuid.Must(uuid.NewV7())}
		checked := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
		link := service.WantLink{ID: key.LinkID, URL: "https://shop.example/loafers", Price: &service.Money{Minor: 7500, Currency: "GBP"}, CheckedAt: &checked}
		ctx := t.Context()
		store.EXPECT().GetWantLink(ctx, key).Return(link, nil).Once()
		reader.EXPECT().Scrape(ctx, link.URL).Return(service.ProductDetails{}, service.ErrProductPageUnavailable).Once()
		store.EXPECT().ListWants(ctx).Return([]service.Want{
			{Kind: service.WantStyle, Name: "Olive chore jacket", Links: []service.WantLink{{URL: "https://shop.example/jacket"}}},
			{ID: key.WantID, Kind: service.WantProduct, Name: "Brown suede loafers", Links: []service.WantLink{link}},
		}, nil).Twice()
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/wishlist", nil)
		r.Header.Set("HX-Request", "true")
		r.SetPathValue("id", key.WantID.String())
		r.SetPathValue("linkID", key.LinkID.String())
		w := httptest.NewRecorder()
		h.CheckPrice(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		require.Contains(t, body, "Couldn’t read a price")
		require.Contains(t, body, "75.00 GBP")
		require.Contains(t, body, "12 Dec 2026")
		require.NotContains(t, body, ">Olive chore jacket</h3>")

		w = httptest.NewRecorder()
		h.Show(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/wishlist", nil))
		body = w.Body.String()
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, body, `hx-history="false"`)
		style := strings.Index(body, ">Olive chore jacket</h3>")
		product := strings.Index(body, ">Brown suede loafers</h3>")
		lookingFor := strings.Index(body, ">Looking for</h2>")
		savedProducts := strings.Index(body, ">Saved products</h2>")
		require.GreaterOrEqual(t, lookingFor, 0)
		require.Less(t, lookingFor, style)
		require.Less(t, style, savedProducts)
		require.Less(t, savedProducts, product)
	})
}

func wishlistHandlerForTest(store service.WishlistStore, reader service.WishlistProductReader) *handlers.WishlistHandler {
	return handlers.NewWishlistHandler(handlers.NewWishlistHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: store,
		Prices: service.NewWishlistService(store, reader), Validate: validator.New(),
	})
}
