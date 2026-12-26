package handlers_test

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/config"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	handlermocks "gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWishlistNavigation(t *testing.T) {
	id := uuid.Must(uuid.FromString("58aaddde-adb6-4d4a-a81c-41b249701aca"))

	for _, tt := range []struct {
		name, body, header string
		status             int
	}{
		{"plain form", "kind=product&name=Boots&urls=https%3A%2F%2Fshop.example%2Fboots", "Location", http.StatusSeeOther},
		{"HTMX form", "kind=style&name=Boots", "HX-Redirect", http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := service.CreateWantInput{Kind: service.WantStyle, Name: "Boots"}
			if tt.header == "Location" {
				in.Kind, in.URL = service.WantProduct, "https://shop.example/boots"
			}
			store := mocks.NewMockWishlistStore(t)
			store.EXPECT().CreateWant(t.Context(), in).Return(service.Want{ID: id, Kind: in.Kind, Name: in.Name}, nil).Once()
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist", strings.NewReader(tt.body))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if tt.header == "HX-Redirect" {
				r.Header.Set("HX-Request", "true")
			}
			w := httptest.NewRecorder()

			h.Create(w, r)

			require.Equal(t, tt.status, w.Code)
			require.Equal(t, "/wishlist/"+id.String(), w.Header().Get(tt.header))
		})
	}
}

func TestUnitWishlistHandlerCandidateURLs(t *testing.T) {
	const first = "https://www.vinted.co.uk/items/2-trousers"
	const second = "https://www.vinted.co.uk/items/1-trousers"
	for _, tt := range []struct {
		name, body, contentType string
		valid                   bool
	}{
		{"JSON", `{"kind":"style","name":"Trousers","urls":"  https://www.vinted.co.uk/items/2-trousers\r\n\nhttps://www.vinted.co.uk/items/1-trousers\nhttps://www.vinted.co.uk/items/2-trousers"}`, "application/json", true},
		{"form", url.Values{"kind": {"style"}, "name": {"Trousers"}, "urls": {first + "\n" + second}}.Encode(), "application/x-www-form-urlencoded", true},
		{"invalid last", `{"kind":"style","name":"Trousers","urls":"https://vinted.co.uk/items/2\ninvalid"}`, "application/json", false},
		{"credentials", `{"kind":"style","name":"Trousers","urls":"https://user:pass@vinted.co.uk/items/2"}`, "application/json", false},
		{"too many", url.Values{"kind": {"style"}, "name": {"Trousers"}, "urls": {strings.Repeat(first+"\n", 9)}}.Encode(), "application/x-www-form-urlencoded", false},
		{"exact product", `{"kind":"product","name":"Trousers","url":"https://shop.example/2","urls":"https://shop.example/1"}`, "application/json", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			if tt.valid {
				store.EXPECT().CreateWant(t.Context(), service.CreateWantInput{
					Kind: service.WantStyle, Name: "Trousers", CandidateURLs: []string{first, second},
				}).Return(service.Want{Kind: service.WantStyle, Name: "Trousers"}, nil).Once()
			}
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist", strings.NewReader(tt.body))
			r.Header.Set("Content-Type", tt.contentType)
			w := httptest.NewRecorder()
			h.Create(w, r)
			if tt.valid {
				require.Equal(t, http.StatusSeeOther, w.Code)
				return
			}
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Contains(t, w.Body.String(), `role="alert"`)
		})
	}
}

func TestUnitWishlistHandlerLinkImage(t *testing.T) {
	for _, tt := range []struct {
		name   string
		err    error
		status int
	}{
		{"owner", nil, http.StatusOK},
		{"missing", service.ErrNotFound, http.StatusNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			key := service.WantLinkKey{WantID: uuid.Must(uuid.NewV7()), LinkID: uuid.Must(uuid.NewV7())}
			image := service.WantLinkImage{Data: []byte("thumbnail"), ContentType: "image/jpeg"}
			store.EXPECT().GetWantLinkImage(t.Context(), key).Return(image, tt.err).Once()
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/wishlist/image", nil)
			r.SetPathValue("id", key.WantID.String())
			r.SetPathValue("linkID", key.LinkID.String())
			w := httptest.NewRecorder()
			h.LinkImage(w, r)
			require.Equal(t, tt.status, w.Code)
			if tt.err == nil {
				require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
				require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
				require.Equal(t, "image/jpeg", w.Header().Get("Content-Type"))
				require.Equal(t, image.Data, w.Body.Bytes())
			}
		})
	}
}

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

func TestUnitWishlistHandlerSwatchAndFormality(t *testing.T) {
	for _, tt := range []struct {
		name, contentType, body string
		wantStatus              int
		wantBody                string
		wantCreate              *service.CreateWantInput
	}{
		{
			name: "json create", contentType: "application/json", wantStatus: http.StatusOK,
			body:       `{"kind":"style","name":"Chinos","category":"Bottoms","swatch":"Navy","formality":"smart_casual"}`,
			wantCreate: &service.CreateWantInput{Kind: service.WantStyle, Name: "Chinos", Category: "Bottoms", Swatch: "Navy", Formality: "smart_casual"},
		},
		{
			name: "form create", contentType: "application/x-www-form-urlencoded", wantStatus: http.StatusOK,
			body:       "kind=style&name=Chinos&swatch=Light+blue&formality=casual",
			wantCreate: &service.CreateWantInput{Kind: service.WantStyle, Name: "Chinos", Swatch: "Light blue", Formality: "casual"},
		},
		{
			name: "unknown swatch", contentType: "application/json", wantStatus: http.StatusBadRequest,
			body: `{"kind":"style","name":"Chinos","swatch":"Teal"}`, wantBody: `role="alert"`,
		},
		{
			name: "unknown formality", contentType: "application/json", wantStatus: http.StatusBadRequest,
			body: `{"kind":"style","name":"Chinos","formality":"black_tie"}`, wantBody: "formality must be one of",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			if tt.wantCreate != nil {
				store.EXPECT().CreateWant(t.Context(), *tt.wantCreate).Return(service.Want{Kind: service.WantStyle, Name: "Chinos"}, nil).Once()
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

func TestUnitWishlistHandlerDetailShowsNewOutfits(t *testing.T) {
	for _, tt := range []struct {
		name     string
		outfits  service.WantOutfits
		ok       bool
		wantBody string
		hidden   bool
	}{
		{name: "exact count", outfits: service.WantOutfits{NewOutfits: 6}, ok: true, wantBody: "Would add +6 outfits"},
		{name: "upper bound", outfits: service.WantOutfits{NewOutfits: 9, UpperBound: true}, ok: true, wantBody: "Would add up to +9 outfits · set a formality for an exact count"},
		{name: "upper bound of zero still shows", outfits: service.WantOutfits{UpperBound: true}, ok: true, wantBody: "Would add up to +0 outfits"},
		{name: "zero is hidden", outfits: service.WantOutfits{}, ok: true, hidden: true},
		{name: "non-core is hidden", hidden: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want := service.Want{ID: uuid.Must(uuid.NewV7()), Kind: service.WantStyle, Name: "Chinos", Category: "Bottoms", Swatch: "Navy", Formality: "smart_casual"}
			store := mocks.NewMockWishlistStore(t)
			store.EXPECT().GetWant(t.Context(), want.ID).Return(want, nil).Once()
			counter := handlermocks.NewMockWantOutfitCounter(t)
			counter.EXPECT().WantNewOutfits(t.Context(), want).Return(tt.outfits, tt.ok, nil).Once()
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Outfits: counter})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("/wishlist/%s", want.ID), nil)
			r.SetPathValue("id", want.ID.String())
			w := httptest.NewRecorder()

			h.Detail(w, r)

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			require.Contains(t, body, "Navy")
			require.Contains(t, body, "Smart casual")
			if tt.hidden {
				require.NotContains(t, body, "data-want-outfits")
				return
			}
			require.Contains(t, body, tt.wantBody)
		})
	}
}

func TestUnitWishlistHandlerEditForm(t *testing.T) {
	want := service.Want{ID: uuid.Must(uuid.NewV7()), Kind: service.WantStyle, Name: "Chinos", Category: "Bottoms", Swatch: "Navy", Formality: "smart_casual"}

	for _, tt := range []struct {
		name string
		htmx bool
		page bool
	}{
		{name: "inline fragment", htmx: true},
		{name: "page without JavaScript", page: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			store.EXPECT().GetWant(t.Context(), want.ID).Return(want, nil).Once()
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("/wishlist/%s/edit", want.ID), nil)
			if tt.htmx {
				r.Header.Set("HX-Request", "true")
			}
			r.SetPathValue("id", want.ID.String())
			w := httptest.NewRecorder()

			h.EditForm(w, r)

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			require.Contains(t, body, `name="swatch" value="Navy" checked`)
			require.Contains(t, body, `name="formality" value="smart_casual" checked`)
			require.Contains(t, body, fmt.Sprintf(`action="/wishlist/%s/edit"`, want.ID))
			require.Equal(t, tt.page, strings.Contains(body, "<html"))
		})
	}

	t.Run("missing want", func(t *testing.T) {
		store := mocks.NewMockWishlistStore(t)
		store.EXPECT().GetWant(t.Context(), want.ID).Return(service.Want{}, service.ErrNotFound).Once()
		h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store})
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("/wishlist/%s/edit", want.ID), nil)
		r.SetPathValue("id", want.ID.String())
		w := httptest.NewRecorder()

		h.EditForm(w, r)

		require.Equal(t, http.StatusNotFound, w.Code)
	})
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
	require.Contains(t, w.Header().Get("HX-Redirect"), "/wishlist/")
}

func TestUnitWishlistHandlerRenderSurvivesMySizesFailure(t *testing.T) {
	want := service.Want{ID: uuid.Must(uuid.NewV7()), Kind: service.WantStyle, Name: "Boots", Category: "Shoes"}
	for _, tt := range []struct {
		name string
		call func(h *handlers.WishlistHandler, w http.ResponseWriter, r *http.Request)
	}{
		{"detail page", func(h *handlers.WishlistHandler, w http.ResponseWriter, r *http.Request) { h.Detail(w, r) }},
		{"edit card", func(h *handlers.WishlistHandler, w http.ResponseWriter, r *http.Request) { h.Edit(w, r) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			store.EXPECT().GetWant(t.Context(), want.ID).Return(want, nil).Once()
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
		productWant := service.Want{ID: key.WantID, Kind: service.WantProduct, Name: "Brown suede loafers", Links: []service.WantLink{link}}
		store.EXPECT().GetWant(ctx, key.WantID).Return(productWant, nil).Once()
		store.EXPECT().ListWants(ctx).Return([]service.Want{
			{Kind: service.WantStyle, Name: "Olive chore jacket", Links: []service.WantLink{{URL: "https://shop.example/jacket"}}}, productWant,
		}, nil).Once()
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/wishlist", nil)
		r.Header.Set("HX-Request", "true")
		r.SetPathValue("id", key.WantID.String())
		r.SetPathValue("linkID", key.LinkID.String())
		w := httptest.NewRecorder()
		h.CheckPrice(w, r)
		require.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		require.Contains(t, body, "Couldn’t read a price")
		require.Contains(t, body, "£75")
		require.Contains(t, body, "checked 12 Dec")
		require.NotContains(t, body, ">Olive chore jacket</h2>")

		w = httptest.NewRecorder()
		h.Show(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/wishlist", nil))
		body = w.Body.String()
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, body, `hx-history="false"`)
		styleSection := strings.Index(body, `id="wishlist-styles"`)
		style := strings.Index(body, ">Olive chore jacket</h2>")
		productSection := strings.Index(body, `id="wishlist-cards"`)
		product := strings.Index(body, ">Brown suede loafers</h2>")
		require.GreaterOrEqual(t, styleSection, 0)
		require.Greater(t, style, styleSection)
		require.Greater(t, productSection, style)
		require.Greater(t, product, productSection)
	})
}

func TestUnitWishlistBuyCheck(t *testing.T) {
	want := service.Want{
		ID: uuid.Must(uuid.NewV7()), Kind: service.WantProduct, Name: "Linen shirt",
		Links: []service.WantLink{{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/shirt"}},
	}
	done := service.BuyCheckState{Latest: &service.BuyCheckResult{Verdict: service.BuyVerdictBuy, Reason: "Fills a gap."}}
	for _, tt := range []struct {
		name       string
		method     string
		enqueueErr error
		getErr     error
		aiOff      bool
		state      service.BuyCheckState
		wantStatus int
		contains   []string
		absent     []string
	}{
		{
			name: "enqueue returns the running card", method: http.MethodPost, state: service.BuyCheckState{Running: true},
			wantStatus: http.StatusOK, contains: []string{"Checking", "Linen shirt"},
		},
		{
			name: "want without link", method: http.MethodPost, enqueueErr: service.ErrWantNoLink,
			wantStatus: http.StatusBadRequest, contains: []string{"Add a shop link"},
		},
		{
			name: "want not found", method: http.MethodPost, enqueueErr: service.ErrNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			name: "poll while running", method: http.MethodGet, state: service.BuyCheckState{Running: true},
			wantStatus: http.StatusOK, contains: []string{"every 2s"}, absent: []string{"<article"},
		},
		{
			name: "poll when done leaves draft forms in place", method: http.MethodGet, state: done,
			wantStatus: http.StatusOK, contains: []string{"Fills a gap.", "Linen shirt", `hx-swap-oob="true"`},
			absent: []string{"every 2s", "<article", `name="image"`, `name="brand"`},
		},
		{
			name: "unconfigured check is off", method: http.MethodGet, aiOff: true,
			wantStatus: http.StatusOK, contains: []string{"Set up AI in Settings", "disabled"},
			absent: []string{`hx-trigger="every 2s"`, `hx-post=`},
		},
		{
			name: "poll failure swaps retry and a toast", method: http.MethodGet, state: service.BuyCheckState{Failed: "Provider unavailable"},
			wantStatus: http.StatusOK, contains: []string{"Try again", "Provider unavailable", `id="toast-container" hx-swap-oob="true"`},
			absent: []string{`hx-trigger="every 2s"`},
		},
		{
			name: "poll for missing want", method: http.MethodGet, getErr: service.ErrNotFound,
			wantStatus: http.StatusNotFound,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.Must(uuid.NewV7())
			store := mocks.NewMockWishlistStore(t)
			checks := handlermocks.NewMockBuyChecker(t)
			if tt.method == http.MethodPost {
				checks.EXPECT().Enqueue(mock.Anything, userID, want.ID).Return(tt.enqueueErr).Once()
				if tt.enqueueErr == nil {
					store.EXPECT().GetWant(mock.Anything, want.ID).Return(want, nil).Once()
				}
			} else {
				store.EXPECT().GetWant(mock.Anything, want.ID).Return(want, tt.getErr).Once()
			}
			if tt.enqueueErr == nil && tt.getErr == nil {
				checks.EXPECT().States(mock.Anything, mock.Anything).Return(map[uuid.UUID]service.BuyCheckState{want.ID: tt.state}, nil).Once()
			}
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Checks: checks})
			r := authedRequest(t, tt.method, "/wishlist/"+want.ID.String()+"/buy-check", nil, userID)
			if tt.aiOff {
				r = r.WithContext(config.WithoutAI(r.Context()))
			}
			r.Header.Set("HX-Request", "true")
			r.SetPathValue("id", want.ID.String())
			w := httptest.NewRecorder()
			if tt.method == http.MethodPost {
				h.BuyCheck(w, r)
			} else {
				h.BuyCheckStatus(w, r)
			}
			require.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.contains {
				require.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.absent {
				require.NotContains(t, w.Body.String(), s)
			}
			if tt.method == http.MethodGet && tt.wantStatus == http.StatusOK && !tt.state.Running {
				require.Empty(t, w.Header().Get("HX-Retarget"))
			}
		})
	}
}

func TestUnitWishlistCheckLink(t *testing.T) {
	for _, tt := range []struct {
		name       string
		body       string
		wantStatus int
		create     bool
	}{
		{name: "bad url", body: "url=not-a-url", wantStatus: http.StatusBadRequest},
		{name: "javascript url", body: "url=javascript:alert(1)", wantStatus: http.StatusBadRequest},
		{name: "creates and checks", body: "url=https://www.shop.example/shirt", wantStatus: http.StatusOK, create: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.Must(uuid.NewV7())
			store := mocks.NewMockWishlistStore(t)
			checks := handlermocks.NewMockBuyChecker(t)
			var created service.Want
			if tt.create {
				created = service.Want{
					ID: uuid.Must(uuid.NewV7()), Kind: service.WantProduct, Name: "shop.example",
					Links: []service.WantLink{{ID: uuid.Must(uuid.NewV7()), URL: "https://www.shop.example/shirt"}},
				}
				store.EXPECT().CreateWant(mock.Anything, service.CreateWantInput{
					Kind: service.WantProduct, Name: "shop.example", URL: "https://www.shop.example/shirt",
				}).Return(created, nil).Once()
				checks.EXPECT().Enqueue(mock.Anything, userID, created.ID).Return(nil).Once()
			}
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Checks: checks})
			r := authedRequest(t, http.MethodPost, "/wishlist/check-link", strings.NewReader(tt.body), userID)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()
			h.CheckLink(w, r)
			require.Equal(t, tt.wantStatus, w.Code)
			if tt.create {
				require.Equal(t, "/wishlist/"+created.ID.String(), w.Header().Get("HX-Redirect"))
			}
		})
	}
}

func TestUnitWishlistFromItem(t *testing.T) {
	itemID := uuid.Must(uuid.NewV7())
	source := "https://shop.example/bomber"
	storeErr := errors.New("db down")

	for _, tt := range []struct {
		name   string
		items  []service.Item
		want   *service.CreateWantInput
		err    error
		status int
	}{
		{
			name:   "brand and link make a product",
			items:  []service.Item{{ID: itemID, Name: "Rust Bomber Jacket", Brand: "Arket", Category: "Outerwear", SourceURL: source}},
			want:   &service.CreateWantInput{Kind: service.WantProduct, Name: "Arket Rust Bomber Jacket", Notes: "Another one like my Rust Bomber Jacket", URL: source, Brand: "Arket", Category: "Outerwear"},
			status: http.StatusOK,
		},
		{
			name:   "no link saves a style",
			items:  []service.Item{{ID: itemID, Name: "Rust Bomber Jacket", Archived: true}},
			want:   &service.CreateWantInput{Kind: service.WantStyle, Name: "Rust Bomber Jacket", Notes: "Another one like my Rust Bomber Jacket"},
			status: http.StatusOK,
		},
		{name: "unknown item", status: http.StatusNotFound},
		{
			name:   "store failure",
			items:  []service.Item{{ID: itemID, Name: "Rust Bomber Jacket"}},
			want:   &service.CreateWantInput{Kind: service.WantStyle, Name: "Rust Bomber Jacket", Notes: "Another one like my Rust Bomber Jacket"},
			err:    storeErr,
			status: http.StatusInternalServerError,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			if tt.want != nil {
				store.EXPECT().CreateWant(t.Context(), *tt.want).Return(service.Want{ID: uuid.Must(uuid.NewV7())}, tt.err).Once()
			}
			items := mocks.NewMockItemLister(t)
			items.EXPECT().ListItemsByID(t.Context(), []uuid.UUID{itemID}).Return(tt.items, nil).Once()
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Items: items})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/items/x/wishlist", nil)
			r.Header.Set("HX-Request", "true")
			r.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			h.FromItem(w, r)

			require.Equal(t, tt.status, w.Code)
			if tt.status == http.StatusOK {
				require.Contains(t, w.Body.String(), "Added to wishlist")
				require.Contains(t, w.Body.String(), `href="/wishlist"`)
				require.Contains(t, w.Body.String(), "Open")
			}
		})
	}
}

type wishlistHandlerTestInput struct {
	Store      service.WishlistStore
	Checks     handlers.BuyChecker
	Reader     service.WishlistProductReader
	MySizes    []service.MySize
	MySizesErr error
	Outfits    handlers.WantOutfitCounter
	Items      service.ItemLister
}

func wishlistHandlerForTest(t *testing.T, in wishlistHandlerTestInput) *handlers.WishlistHandler {
	lister := mocks.NewMockMySizeLister(t)
	lister.EXPECT().ListMySizes(mock.Anything).Return(in.MySizes, in.MySizesErr).Maybe()
	checks := in.Checks
	if checks == nil {
		m := handlermocks.NewMockBuyChecker(t)
		m.EXPECT().States(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
		checks = m
	}
	var items = in.Items
	if items == nil {
		m := mocks.NewMockItemLister(t)
		m.EXPECT().ListItems(mock.Anything).Return(nil, nil).Maybe()
		items = m
	}
	return handlers.NewWishlistHandler(handlers.NewWishlistHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: in.Store, BuyCheck: checks, Items: items, Outfits: in.Outfits,
		Wishlist: service.NewWishlistService(service.NewWishlistServiceInput{Store: in.Store, Reader: in.Reader, MySizes: lister}),
		Validate: httptransport.NewRequestValidator(),
	})
}
