package service_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitProductImportService_Preview(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		details    service.ProductDetails
		text       string
		extract    ai.ProductExtract
		extractErr error
		wantAI     bool
		want       service.ProductDetails
	}{
		{
			name:    "complete page skips ai",
			details: service.ProductDetails{Title: "Chinos", Brand: "Mr Marvis", Category: "Bottoms", Color: "Navy", Description: "Slim chinos.", Materials: []service.Material{{Name: "Cotton"}}},
			text:    "Title: Chinos",
			want:    service.ProductDetails{Title: "Chinos", Brand: "Mr Marvis", Category: "Bottoms", Color: "Navy", Description: "Slim chinos.", Materials: []service.Material{{Name: "Cotton"}}},
		},
		{
			name:    "ai fills the gaps",
			details: service.ProductDetails{Title: "Chinos", Brand: "Mr Marvis"},
			text:    "Title: Chinos\nBrand: Mr Marvis",
			extract: ai.ProductExtract{Category: "Bottoms", Color: "Navy", Description: "Slim chinos.", Materials: []ai.ProductMaterial{{Name: "Cotton"}}},
			wantAI:  true,
			want:    service.ProductDetails{Title: "Chinos", Brand: "Mr Marvis", Category: "Bottoms", Color: "Navy", Description: "Slim chinos.", Materials: []service.Material{{Name: "Cotton"}}},
		},
		{
			name:    "ai fills care and material part",
			details: service.ProductDetails{Title: "Chinos", Brand: "Mr Marvis"},
			text:    "Title: Chinos\nBrand: Mr Marvis\nPage text: Machine wash cold.",
			extract: ai.ProductExtract{Category: "Bottoms", Materials: []ai.ProductMaterial{{Name: "Cotton", Part: "Shell"}}, WashingDetails: "Machine wash cold."},
			wantAI:  true,
			want:    service.ProductDetails{Title: "Chinos", Brand: "Mr Marvis", Category: "Bottoms", Materials: []service.Material{{Name: "Cotton", Part: "Shell"}}, WashingDetails: "Machine wash cold."},
		},
		{
			name:       "ai failure keeps deterministic",
			details:    service.ProductDetails{Title: "Chinos"},
			text:       "Title: Chinos",
			extractErr: assert.AnError,
			wantAI:     true,
			want:       service.ProductDetails{Title: "Chinos"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			scraper := mocks.NewMockPageScraper(t)
			extractor := mocks.NewMockProductExtractor(t)
			scraper.EXPECT().ScrapePage(mock.Anything, "https://shop.example/p/1").Return(service.ProductPage{Details: tt.details, Text: tt.text}, nil)
			if tt.wantAI {
				extractor.EXPECT().ExtractProduct(mock.Anything, tt.text).Return(tt.extract, tt.extractErr)
			}

			svc := service.NewProductImportService(service.NewProductImportServiceInput{
				Logger:    discardLogger(),
				Scraper:   scraper,
				Extractor: extractor,
				Photos:    mocks.NewMockImageStorage(t),
				Items:     mocks.NewMockItemStore(t),
			})

			got, err := svc.Preview(t.Context(), "https://shop.example/p/1")
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Details)
		})
	}
}

func TestUnitProductImportService_PreviewPastedPage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		page     service.ProductPage
		parseErr error
		wantAI   bool
		want     service.ProductDetails
		wantErr  error
	}{
		{
			name:   "pasted page gets ai gap-fill",
			page:   service.ProductPage{Details: service.ProductDetails{Title: "Alnö", Brand: "Myrqvist"}, Text: "Title: Alnö"},
			wantAI: true,
			want:   service.ProductDetails{Title: "Alnö", Brand: "Myrqvist", Category: "Shoes"},
		},
		{name: "parse error", parseErr: service.ErrInvalidProductURL, wantErr: service.ErrInvalidProductURL},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			scraper := mocks.NewMockPageScraper(t)
			extractor := mocks.NewMockProductExtractor(t)
			scraper.EXPECT().ParsePage("https://shop.example/p/1", "<html>").Return(tt.page, tt.parseErr)
			if tt.wantAI {
				extractor.EXPECT().ExtractProduct(mock.Anything, tt.page.Text).Return(ai.ProductExtract{Category: "Shoes"}, nil)
			}

			svc := service.NewProductImportService(service.NewProductImportServiceInput{
				Logger:    discardLogger(),
				Scraper:   scraper,
				Extractor: extractor,
				Photos:    mocks.NewMockImageStorage(t),
				Items:     mocks.NewMockItemStore(t),
			})

			got, err := svc.PreviewPastedPage(t.Context(), "https://shop.example/p/1", "<html>")
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Details)
		})
	}
}

func TestUnitProductImportService_Create(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3, 4}

	input := service.CreateItemFromLinkInput{
		SourceURL:   "https://shop.example/p/1",
		ImageURL:    "https://cdn.example.com/img.png",
		Name:        "Chinos",
		Description: "Slim chinos.",
		Category:    "Bottoms",
		Brand:       "Mr Marvis",
		Color:       "Navy",
		Materials:   []service.Material{{Name: "Cotton"}},
		Price:       &service.Money{Minor: 8990, Currency: "EUR"},
	}

	created := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chinos", Category: "Bottoms"}

	scraper := mocks.NewMockPageScraper(t)
	photos := mocks.NewMockImageStorage(t)
	items := mocks.NewMockItemStore(t)

	scraper.EXPECT().FetchImage(mock.Anything, "https://cdn.example.com/img.png").Return(png, "image/png", nil)
	photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.MatchedBy(func(key string) bool {
		return len(key) > 0
	}), "image/png").Return(nil)
	items.EXPECT().CreateItem(mock.Anything, userID, mock.MatchedBy(func(in service.CreateItemInput) bool {
		return in.Name == "Chinos" && in.Category == "Bottoms" && in.Brand == "Mr Marvis" &&
			in.Color == "Navy" && len(in.Materials) == 1 && in.Materials[0].Name == "Cotton" && in.SourceURL == "https://shop.example/p/1" &&
			in.ImageURL != ""
	})).Return(created, nil)

	svc := service.NewProductImportService(service.NewProductImportServiceInput{
		Logger:    discardLogger(),
		Scraper:   scraper,
		Extractor: mocks.NewMockProductExtractor(t),
		Photos:    photos,
		Items:     items,
	})

	got, err := svc.Create(t.Context(), userID, input)
	require.NoError(t, err)
	assert.Equal(t, created, got)
}

func TestUnitProductImportService_CreateWithUploadedImage(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	uploaded := testJPEG(t)
	created := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chinos"}

	tests := []struct {
		name     string
		imageURL string
	}{
		{name: "no scraped photo", imageURL: ""},
		{name: "upload wins over scraped photo", imageURL: "https://cdn.example.com/img.png"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			photos := mocks.NewMockImageStorage(t)
			items := mocks.NewMockItemStore(t)

			photos.EXPECT().UploadImage(mock.Anything, userID, mock.MatchedBy(func(data []byte) bool {
				return bytes.HasPrefix(data, []byte("\x89PNG"))
			}), mock.MatchedBy(func(key string) bool {
				return strings.HasPrefix(key, "items/"+userID.String()+"/") && strings.HasSuffix(key, ".png")
			}), "image/png").Return(nil)
			items.EXPECT().CreateItem(mock.Anything, userID, mock.MatchedBy(func(in service.CreateItemInput) bool {
				return in.ImageURL != "" && in.SourceURL == "https://shop.example/p/1"
			})).Return(created, nil)

			svc := service.NewProductImportService(service.NewProductImportServiceInput{
				Logger:    discardLogger(),
				Scraper:   mocks.NewMockPageScraper(t),
				Extractor: mocks.NewMockProductExtractor(t),
				Photos:    photos,
				Items:     items,
			})

			got, err := svc.Create(t.Context(), userID, service.CreateItemFromLinkInput{
				SourceURL: "https://shop.example/p/1",
				ImageURL:  tt.imageURL,
				ImageData: uploaded,
				Name:      "Chinos",
				Category:  "Bottoms",
			})
			require.NoError(t, err)
			assert.Equal(t, created, got)
		})
	}
}

func TestUnitProductImportService_CreateValidation(t *testing.T) {
	t.Parallel()

	svc := service.NewProductImportService(service.NewProductImportServiceInput{
		Logger:    discardLogger(),
		Scraper:   mocks.NewMockPageScraper(t),
		Extractor: mocks.NewMockProductExtractor(t),
		Photos:    mocks.NewMockImageStorage(t),
		Items:     mocks.NewMockItemStore(t),
	})

	_, err := svc.Create(t.Context(), uuid.Must(uuid.NewV7()), service.CreateItemFromLinkInput{})
	require.ErrorIs(t, err, service.ErrInvalidItem)
}

func testJPEG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil))
	return buf.Bytes()
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
