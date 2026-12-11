package handlers_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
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
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitProductImportHandler_Preview(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		form       url.Values
		setup      func(*mocks.MockProductImportService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "renders prefilled preview",
			form: url.Values{"url": {"https://shop.example/p/1"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Preview(mock.Anything, "https://shop.example/p/1").Return(service.ProductLinkPreview{
					Details: service.ProductDetails{
						Title:       "Navy Chinos",
						Brand:       "Mr Marvis",
						Category:    "Bottoms",
						Description: "Slim chinos.",
						ImageURLs:   []string{"https://cdn.example.com/a.jpg"},
					},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`value="Navy Chinos"`, `value="Mr Marvis"`, "Slim chinos.", "https://cdn.example.com/a.jpg"},
		},
		{
			name:       "empty link",
			form:       url.Values{"url": {"  "}},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Add a shop link first"},
		},
		{
			name: "invalid url",
			form: url.Values{"url": {"::nope"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Preview(mock.Anything, "::nope").Return(service.ProductLinkPreview{}, service.ErrInvalidProductURL)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"doesn&#39;t look like a web link", "Retry"},
		},
		{
			name: "page unavailable",
			form: url.Values{"url": {"https://shop.example/p/1"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Preview(mock.Anything, "https://shop.example/p/1").Return(service.ProductLinkPreview{}, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Couldn&#39;t read that page", "Retry", "Paste page source", `name="page_html"`},
		},
		{
			name: "nothing found",
			form: url.Values{"url": {"https://shop.example/p/1"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Preview(mock.Anything, "https://shop.example/p/1").Return(service.ProductLinkPreview{}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No product details found", "Retry"},
		},
		{
			name: "pasted page source",
			form: url.Values{"url": {"https://shop.example/p/1"}, "page_html": {"<html>Alnö</html>"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().PreviewPastedPage(mock.Anything, "https://shop.example/p/1", "<html>Alnö</html>").Return(service.ProductLinkPreview{
					Details: service.ProductDetails{Title: "Alnö", Brand: "Myrqvist"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`value="Alnö"`, `value="Myrqvist"`},
		},
		{
			name: "pasted page source unreadable",
			form: url.Values{"url": {"https://shop.example/p/1"}, "page_html": {"junk"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().PreviewPastedPage(mock.Anything, "https://shop.example/p/1", "junk").Return(service.ProductLinkPreview{}, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Couldn&#39;t read that page source", "Paste page source"},
		},
		{
			name: "pasted page source without details",
			form: url.Values{"url": {"https://shop.example/p/1"}, "page_html": {"<p>hi</p>"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().PreviewPastedPage(mock.Anything, "https://shop.example/p/1", "<p>hi</p>").Return(service.ProductLinkPreview{}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No product details found in that page source"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockProductImportService(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			handler := handlers.NewProductImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/items/from-link/preview", strings.NewReader(tt.form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			handler.Preview(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitProductImportHandler_Batch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		urls        string
		wantStatus  int
		wantInBody  []string
		wantPending int
	}{
		{
			name:        "one card per link",
			urls:        "https://shop.example/p/1\nhttps://shop.example/p/2",
			wantStatus:  http.StatusOK,
			wantInBody:  []string{"https://shop.example/p/1", "https://shop.example/p/2"},
			wantPending: 2,
		},
		{
			name:        "drops blanks and duplicates",
			urls:        "\n  https://shop.example/p/1  \n\nhttps://shop.example/p/1\n",
			wantStatus:  http.StatusOK,
			wantInBody:  []string{"https://shop.example/p/1"},
			wantPending: 1,
		},
		{
			name:       "no links",
			urls:       " \n ",
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Add a shop link first"},
		},
		{
			name:       "too many links",
			urls:       manyLinks(11),
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Add up to 10 links at a time"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := handlers.NewProductImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), mocks.NewMockProductImportService(t))

			w := httptest.NewRecorder()
			form := url.Values{"urls": {tt.urls}}
			req := httptest.NewRequest(http.MethodPost, "/items/from-link/batch", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			handler.Batch(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			assert.Equal(t, tt.wantPending, strings.Count(w.Body.String(), "Waiting…"))
		})
	}
}

func TestUnitProductImportHandler_Create(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Chinos", Category: "Bottoms"}

	tests := []struct {
		name       string
		form       url.Values
		setup      func(*mocks.MockProductImportService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "creates the item",
			form: url.Values{
				"name":        {"Navy Chinos"},
				"category":    {"Bottoms"},
				"brand":       {"Mr Marvis"},
				"color":       {"Navy"},
				"material":    {"Cotton"},
				"price":       {"89.90"},
				"currency":    {"EUR"},
				"source_url":  {"https://shop.example/p/1"},
				"image_url":   {"https://cdn.example.com/a.jpg"},
				"description": {"Slim chinos."},
			},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Create(mock.Anything, userID, mock.MatchedBy(func(in service.CreateItemFromLinkInput) bool {
					return in.Name == "Navy Chinos" && in.Category == "Bottoms" && in.Brand == "Mr Marvis" &&
						in.Price != nil && in.Price.Minor == 8990 && in.Price.Currency == "EUR"
				})).Return(item, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Item Added", "Navy Chinos"},
		},
		{
			name:       "invalid category",
			form:       url.Values{"name": {"X"}, "category": {"Hats"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Pick a category"},
		},
		{
			name:       "invalid price",
			form:       url.Values{"name": {"X"}, "category": {"Tops"}, "price": {"abc"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Price must be a positive amount"},
		},
		{
			name: "missing name",
			form: url.Values{"category": {"Tops"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Create(mock.Anything, userID, mock.Anything).Return(service.Item{}, service.ErrInvalidItem)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Give the item a name"},
		},
		{
			name: "service failure",
			form: url.Values{"name": {"X"}, "category": {"Tops"}},
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Create(mock.Anything, userID, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusBadGateway,
			wantInBody: []string{"Couldn&#39;t save that item"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockProductImportService(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			handler := handlers.NewProductImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/items/from-link", strings.NewReader(tt.form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			handler.Create(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitProductImportHandler_CreateWithUpload(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Chinos", Category: "Bottoms"}

	tests := []struct {
		name       string
		file       []byte
		setup      func(*mocks.MockProductImportService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "passes the uploaded webp to the service",
			file: testWebPBytes,
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Create(mock.Anything, userID, mock.MatchedBy(func(in service.CreateItemFromLinkInput) bool {
					return in.Name == "Navy Chinos" && in.ImageURL == "https://cdn.example.com/a.jpg" &&
						bytes.Equal(in.ImageData, testWebPBytes)
				})).Return(item, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Item Added"},
		},
		{
			name: "multipart without a file keeps the scraped photo",
			setup: func(s *mocks.MockProductImportService) {
				s.EXPECT().Create(mock.Anything, userID, mock.MatchedBy(func(in service.CreateItemFromLinkInput) bool {
					return in.ImageURL == "https://cdn.example.com/a.jpg" && in.ImageData == nil
				})).Return(item, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Item Added"},
		},
		{
			name:       "rejects a file that is not an image",
			file:       []byte("hello"),
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Only JPEG, PNG, WEBP allowed"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockProductImportService(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			handler := handlers.NewProductImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for k, v := range map[string]string{"name": "Navy Chinos", "category": "Bottoms", "image_url": "https://cdn.example.com/a.jpg"} {
				require.NoError(t, writer.WriteField(k, v))
			}
			if tt.file != nil {
				part, err := writer.CreateFormFile("image", "mine.webp")
				require.NoError(t, err)
				_, err = part.Write(tt.file)
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/items/from-link", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			handler.Create(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitProductImportHandler_ShowFromLink(t *testing.T) {
	t.Parallel()

	svc := mocks.NewMockProductImportService(t)
	svc.EXPECT().ListMaterialSuggestions(mock.Anything).Return([]string{"Bamboo"}, nil)
	handler := handlers.NewProductImportHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)
	w := httptest.NewRecorder()
	handler.ShowFromLink(w, httptest.NewRequest(http.MethodGet, "/items/from-link", nil))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Add from links")
	assert.Contains(t, w.Body.String(), `<option value="Bamboo">`)
}

func manyLinks(n int) string {
	links := make([]string, n)
	for i := range links {
		links[i] = fmt.Sprintf("https://shop.example/p/%d", i)
	}
	return strings.Join(links, "\n")
}
