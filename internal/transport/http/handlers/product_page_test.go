package handlers_test

import (
	"errors"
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

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitProductPageHandler_FillFromLink(t *testing.T) {
	t.Parallel()

	link := "https://shop.example/p/1"
	full := service.ProductDetails{Title: "Oxford Shirt", Brand: "Uniqlo", Price: &service.Money{Minor: 2990, Currency: "GBP"}}

	nuk9 := service.MySize{Category: "Shoes", Brand: "Nike", Size: service.Size{System: service.SizeUK, Value: "9"}}

	tests := []struct {
		name       string
		form       url.Values
		details    service.ProductDetails
		err        error
		noScrape   bool
		mine       []service.MySize
		mineErr    error
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:       "fills every empty field",
			form:       url.Values{"source_url": {link}},
			details:    full,
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="name" value="Oxford Shirt" hx-swap-oob="true"`, `id="brand" value="Uniqlo" hx-swap-oob="true"`,
				`value="29.90" hx-swap-oob="true"`, `<option value="GBP" selected>`,
				"Filled name, brand and price from the link",
			},
		},
		{
			name:       "keeps fields that already have values",
			form:       url.Values{"source_url": {link}, "name": {"My shirt"}, "price": {"10"}},
			details:    full,
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="brand" value="Uniqlo"`, "Filled brand from the link"},
			notInBody:  []string{"Oxford Shirt", "29.90"},
		},
		{
			name:       "skips a currency the picker doesn't offer",
			form:       url.Values{"source_url": {link}},
			details:    service.ProductDetails{Title: "Kimono", Price: &service.Money{Minor: 990000, Currency: "JPY"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Filled name from the link"},
			notInBody:  []string{`name="price"`},
		},
		{
			name:       "nothing left to fill",
			form:       url.Values{"source_url": {link}, "name": {"a"}, "brand": {"b"}, "price": {"1"}},
			details:    full,
			wantStatus: http.StatusOK,
			wantInBody: []string{"Nothing to fill"},
			notInBody:  []string{"hx-swap-oob=\"true\" class=\"border-border bg-accent-light"},
		},
		{
			name:       "fills usual size when empty",
			form:       url.Values{"source_url": {link}, "category": {"Shoes"}, "size_system": {""}},
			details:    service.ProductDetails{Title: "Runner", Brand: "Nike"},
			mine:       []service.MySize{nuk9},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="size-field"`, `hx-swap-oob="true"`, `&#34;system&#34;:&#34;uk&#34;,&#34;value&#34;:&#34;9&#34;`, "Filled name, brand and size from the link"},
		},
		{
			name:       "posted brand overrides scraped brand",
			form:       url.Values{"source_url": {link}, "category": {"Shoes"}, "brand": {"Red Wing"}},
			details:    service.ProductDetails{Title: "Runner", Brand: "Nike"},
			mine:       []service.MySize{nuk9, {Category: "Shoes", Brand: "Red Wing", Size: service.Size{System: service.SizeUK, Value: "8.5"}}},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="size-field"`, `&#34;value&#34;:&#34;8.5&#34;`},
			notInBody:  []string{`&#34;value&#34;:&#34;9&#34;`},
		},
		{
			name:       "keeps an existing size",
			form:       url.Values{"source_url": {link}, "category": {"Shoes"}, "size_system": {"uk"}, "size_value": {"10"}},
			details:    full,
			wantStatus: http.StatusOK,
			wantInBody: []string{"Filled name, brand and price from the link"},
			notInBody:  []string{`id="size-field"`, "size from the link", "and size"},
		},
		{
			name:       "no category no size",
			form:       url.Values{"source_url": {link}},
			details:    full,
			wantStatus: http.StatusOK,
			notInBody:  []string{`id="size-field"`, "and size"},
		},
		{
			name:       "listing sizes fails",
			form:       url.Values{"source_url": {link}, "category": {"Shoes"}},
			details:    full,
			mineErr:    errors.New("boom"),
			wantStatus: http.StatusOK,
			notInBody:  []string{`id="size-field"`, "and size"},
		},
		{
			name:       "no details found",
			form:       url.Values{"source_url": {link}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No product details found"},
		},
		{
			name:       "page unavailable warns",
			form:       url.Values{"source_url": {link}},
			err:        service.ErrProductPageUnavailable,
			wantStatus: http.StatusOK,
			wantInBody: []string{"Couldn&#39;t read that page"},
		},
		{
			name:       "invalid link",
			form:       url.Values{"source_url": {"nope"}},
			err:        service.ErrInvalidProductURL,
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"doesn&#39;t look like a web link"},
		},
		{
			name:       "no link",
			form:       url.Values{"source_url": {"  "}},
			noScrape:   true,
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Add a shop link first"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			scraper := mocks.NewMockProductScraper(t)
			if !tt.noScrape {
				scraper.EXPECT().Scrape(mock.Anything, strings.TrimSpace(tt.form.Get("source_url"))).Return(tt.details, tt.err)
			}
			lister := mocks.NewMockMySizes(t)
			lookup := !tt.noScrape && tt.err == nil && tt.form.Get("category") != "" &&
				tt.form.Get("size_system") == "" && tt.form.Get("size_value") == ""
			if lookup {
				lister.EXPECT().ListMySizes(mock.Anything).Return(tt.mine, tt.mineErr)
			}
			handler := handlers.NewProductPageHandler(handlers.NewProductPageHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Scraper: scraper, MySizes: lister,
			})

			req := authedRequest(t, http.MethodPost, "/items/product-page", strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.FillFromLink(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
