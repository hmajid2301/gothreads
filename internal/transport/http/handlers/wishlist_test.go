package handlers_test

import (
	"errors"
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

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
	handlermocks "gothreads/internal/transport/http/handlers/mocks"
)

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

func TestUnitWishlistHandlerFit(t *testing.T) {
	want := service.Want{ID: uuid.Must(uuid.NewV7()), Kind: service.WantStyle, Name: "Boots", Category: "Shoes"}
	jobID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())

	fit := newHandlerWantFitService(t, want, userID, jobID, service.JobStatusQueued)
	store := mocks.NewMockWishlistStore(t)
	store.EXPECT().ListWants(mock.Anything).Return([]service.Want{want}, nil).Once()

	h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Fit: fit})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/wishlist/"+want.ID.String()+"/fit", nil)
	r = r.WithContext(auth.SetInContext(r.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
	r.Header.Set("HX-Request", "true")
	r.SetPathValue("id", want.ID.String())
	w := httptest.NewRecorder()

	h.Fit(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "Working out how this fits")
}

func TestUnitWishlistHandlerFitStatus(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		status   string
		fitLine  string
		contains string
		absent   string
	}{
		{name: "completed renders the stored fit line", status: service.JobStatusCompleted, fitLine: "Goes with your neutral tees", contains: "Goes with your neutral tees", absent: "Working out how this fits"},
		{name: "queued keeps polling", status: service.JobStatusQueued, contains: "Working out how this fits"},
		{name: "failed shows notice and retry button", status: service.JobStatusFailed, contains: "Try again.", absent: "Working out how this fits"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := service.Want{ID: uuid.Must(uuid.NewV7()), Kind: service.WantStyle, Name: "Boots", Category: "Shoes", FitLine: tt.fitLine}
			fit := newHandlerWantFitService(t, want, userID, jobID, tt.status)
			store := mocks.NewMockWishlistStore(t)
			store.EXPECT().ListWants(mock.Anything).Return([]service.Want{want}, nil).Once()

			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Fit: fit})
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/wishlist/"+want.ID.String()+"/fit/"+jobID.String(), nil)
			r = r.WithContext(auth.SetInContext(r.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			r.Header.Set("HX-Request", "true")
			r.SetPathValue("id", want.ID.String())
			r.SetPathValue("jobID", jobID.String())
			w := httptest.NewRecorder()

			h.FitStatus(w, r)
			require.Equal(t, http.StatusOK, w.Code)
			require.Contains(t, w.Body.String(), tt.contains)
			if tt.absent != "" {
				require.NotContains(t, w.Body.String(), tt.absent)
			}
		})
	}
}

func newHandlerWantFitService(t *testing.T, want service.Want, userID, jobID uuid.UUID, status string) *service.WantFitService {
	t.Helper()

	fitStore := mocks.NewMockWantFitStore(t)
	fitStore.EXPECT().GetWant(mock.Anything, want.ID).Return(want, nil).Maybe()

	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return([]service.Item{{Name: "Tee"}}, nil).Maybe()

	jobs := mocks.NewMockWantFitJobs(t)
	jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{Status: status}, nil).Maybe()

	dispatcher := mocks.NewMockWantFitDispatcher(t)
	dispatcher.EXPECT().EnqueueWantFit(mock.Anything, mock.Anything).Return(service.JobSnapshot{ID: jobID, Status: status}, nil).Maybe()

	return service.NewWantFitService(service.WantFitServiceInput{
		Items:      items,
		Analyzer:   mocks.NewMockWantFitAnalyzer(t),
		Wants:      fitStore,
		Jobs:       jobs,
		Dispatcher: dispatcher,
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
			name: "poll when done swaps the whole card", method: http.MethodGet, state: done,
			wantStatus: http.StatusOK, contains: []string{"Fills a gap.", "<article", "Linen shirt"}, absent: []string{"every 2s"},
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
					store.EXPECT().ListWants(mock.Anything).Return([]service.Want{want}, nil).Once()
				}
			} else {
				store.EXPECT().GetWant(mock.Anything, want.ID).Return(want, tt.getErr).Once()
			}
			if tt.enqueueErr == nil && tt.getErr == nil {
				checks.EXPECT().States(mock.Anything, mock.Anything).Return(map[uuid.UUID]service.BuyCheckState{want.ID: tt.state}, nil).Once()
			}
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Checks: checks})
			r := authedRequest(t, tt.method, "/wishlist/"+want.ID.String()+"/buy-check", nil, userID)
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
				require.Equal(t, "closest article", w.Header().Get("HX-Retarget"))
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
			if tt.create {
				created := service.Want{
					ID: uuid.Must(uuid.NewV7()), Kind: service.WantProduct, Name: "shop.example",
					Links: []service.WantLink{{ID: uuid.Must(uuid.NewV7()), URL: "https://www.shop.example/shirt"}},
				}
				store.EXPECT().CreateWant(mock.Anything, service.CreateWantInput{
					Kind: service.WantProduct, Name: "shop.example", URL: "https://www.shop.example/shirt",
				}).Return(created, nil).Once()
				checks.EXPECT().Enqueue(mock.Anything, userID, created.ID).Return(nil).Once()
				checks.EXPECT().States(mock.Anything, []service.Want{created}).
					Return(map[uuid.UUID]service.BuyCheckState{created.ID: {Running: true}}, nil).Once()
			}
			h := wishlistHandlerForTest(t, wishlistHandlerTestInput{Store: store, Checks: checks})
			r := authedRequest(t, http.MethodPost, "/wishlist/check-link", strings.NewReader(tt.body), userID)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()
			h.CheckLink(w, r)
			require.Equal(t, tt.wantStatus, w.Code)
			if tt.create {
				require.Equal(t, "afterbegin", w.Header().Get("HX-Reswap"))
				require.Equal(t, "#wishlist-cards", w.Header().Get("HX-Retarget"))
				require.Contains(t, w.Body.String(), "Checking")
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
	Fit        *service.WantFitService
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
	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return(nil, nil).Maybe()
	return handlers.NewWishlistHandler(handlers.NewWishlistHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: in.Store, BuyCheck: checks, Items: items,
		Wishlist: service.NewWishlistService(service.NewWishlistServiceInput{Store: in.Store, Reader: in.Reader, MySizes: lister}),
		Fit:      in.Fit,
		Validate: validator.New(),
	})
}
