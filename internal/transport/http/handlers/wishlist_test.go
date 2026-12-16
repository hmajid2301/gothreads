package handlers_test

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/handlers"
	handlermocks "gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWishlistHandlerSizes(t *testing.T) {
	for _, tt := range []struct {
		name, contentType, body string
		wantStatus              int
		wantBody                string
		wantCreate              *service.CreateWantInput
	}{
		{
			name: "json create", contentType: "application/json", wantStatus: http.StatusOK,
			body:       `{"kind":"style","name":"Boots","brand":" Nike ","category":"Shoes","size_system":"uk","size_value":"9"}`,
			wantCreate: &service.CreateWantInput{Kind: service.WantStyle, Name: "Boots", Brand: "Nike", Category: "Shoes", Size: &service.Size{System: service.SizeUK, Value: "9"}},
		},
		{
			name: "form create", contentType: "application/x-www-form-urlencoded", wantStatus: http.StatusOK,
			body:       "kind=style&name=Boots&brand=Nike&category=Shoes&size_system=uk&size_value=9",
			wantCreate: &service.CreateWantInput{Kind: service.WantStyle, Name: "Boots", Brand: "Nike", Category: "Shoes", Size: &service.Size{System: service.SizeUK, Value: "9"}},
		},
		{
			name: "stale category", contentType: "application/json", wantStatus: http.StatusBadRequest,
			body:     `{"kind":"style","name":"Boots","category":"Tops","size_system":"uk","size_value":"9"}`,
			wantBody: "Size system UK isn&#39;t used for Tops",
		},
		{
			name: "size value without system", contentType: "application/json", wantStatus: http.StatusBadRequest,
			body:     `{"kind":"style","name":"Boots","category":"Shoes","size_value":"9"}`,
			wantBody: "Pick a size system for that size.",
		},
		{
			name: "size without category", contentType: "application/json", wantStatus: http.StatusBadRequest,
			body:     `{"kind":"style","name":"Boots","size_system":"uk","size_value":"9"}`,
			wantBody: "Pick a category before choosing a size.",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			if tt.wantCreate != nil {
				store.EXPECT().CreateWant(t.Context(), *tt.wantCreate).Return(service.Want{Kind: service.WantStyle, Name: "Boots"}, nil).Once()
			}
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist", strings.NewReader(tt.body))
			r.Header.Set("Content-Type", tt.contentType)
			r.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()
			h.Create(w, r)
			require.Equal(t, tt.wantStatus, w.Code)
			require.Contains(t, w.Body.String(), tt.wantBody)
		})
	}
}

func TestUnitWishlistHandlerCreateSurvivesMySizesFailure(t *testing.T) {
	store := mocks.NewMockWishlistStore(t)
	store.EXPECT().CreateWant(t.Context(), service.CreateWantInput{Kind: service.WantStyle, Name: "Boots"}).
		Return(service.Want{Kind: service.WantStyle, Name: "Boots"}, nil).Once()
	h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, MySizesErr: errors.New("db down")})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist", strings.NewReader(`{"kind":"style","name":"Boots"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	h.Create(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "Boots")
	require.NotContains(t, w.Body.String(), "usually")
}

func TestUnitWishlistHandlerRenderSurvivesMySizesFailure(t *testing.T) {
	want := service.Want{ID: uuid.Must(uuid.NewV7()), Kind: service.WantStyle, Name: "Boots", Category: "Shoes"}
	for _, tt := range []struct {
		name string
		call func(h *handlers.WishlistHandler, w http.ResponseWriter, r *http.Request)
	}{
		{"show page", func(h *handlers.WishlistHandler, w http.ResponseWriter, r *http.Request) { h.Show(w, r) }},
		{"edit card", func(h *handlers.WishlistHandler, w http.ResponseWriter, r *http.Request) { h.Edit(w, r) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			store.EXPECT().ListWants(t.Context()).Return([]service.Want{want}, nil).Once()
			if tt.name == "edit card" {
				store.EXPECT().UpdateWant(t.Context(), service.UpdateWantInput{ID: want.ID, Name: "Boots", Category: "Shoes"}).Return(nil).Once()
			}
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, MySizesErr: errors.New("db down")})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist", strings.NewReader(`{"name":"Boots","category":"Shoes"}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("HX-Request", "true")
			r.SetPathValue("id", want.ID.String())
			w := httptest.NewRecorder()
			tt.call(h, w, r)
			require.Equal(t, http.StatusOK, w.Code)
			require.Contains(t, w.Body.String(), "Boots")
		})
	}
}

func TestUnitWantDraftCategoryMatchesItemCategories(t *testing.T) {
	field, ok := reflect.TypeOf(handlers.WantDraftForTest{}).FieldByName("Category")
	require.True(t, ok)
	m := regexp.MustCompile(`oneof=([A-Za-z ]+)`).FindStringSubmatch(field.Tag.Get("validate"))
	require.Len(t, m, 2)
	require.Equal(t, service.ItemCategories, strings.Fields(m[1]))
}

func TestUnitWishlistHandler(t *testing.T) {
	for _, tt := range []struct{ name, body string }{
		{"blank name", `{"kind":"style","name":"  "}`},
		{"missing exact URL", `{"kind":"product","name":"Loafers"}`},
		{"non-web URL", `{"kind":"style","name":"Loafers","url":"javascript:alert(1)"}`},
		{"credential-bearing URL", `{"kind":"product","name":"Loafers","url":"https://user:pass@shop.example/shoes"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: mocks.NewMockWishlistStore(t)})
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
		h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: mocks.NewMockWishlistStore(t)})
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
		h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Reader: reader})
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

type wishlistHandlerTestInput struct {
	Store      service.WishlistStore
	Reader     service.WishlistProductReader
	MySizes    []service.MySize
	MySizesErr error
}

func wishlistHandlerForTest(t *testing.T, in wishlistHandlerTestInput) *handlers.WishlistHandler {
	lister := mocks.NewMockMySizeLister(t)
	lister.EXPECT().ListMySizes(mock.Anything).Return(in.MySizes, in.MySizesErr).Maybe()
	return handlers.NewWishlistHandler(handlers.NewWishlistHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: in.Store,
		Wishlist: service.NewWishlistService(service.NewWishlistServiceInput{Store: in.Store, Reader: in.Reader, MySizes: lister}),
		Validate: validator.New(),
	})
}
