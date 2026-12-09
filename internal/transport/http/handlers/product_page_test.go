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

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitProductPageHandler_FillFromLink(t *testing.T) {
	t.Parallel()

	link := "https://shop.example/p/1"
	full := service.ProductDetails{Title: "Oxford Shirt", Brand: "Uniqlo", Price: &service.Money{Minor: 2990, Currency: "GBP"}}

	tests := []struct {
		name       string
		form       url.Values
		details    service.ProductDetails
		err        error
		noScrape   bool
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
			handler := handlers.NewProductPageHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), scraper)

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
