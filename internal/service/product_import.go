package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/imageprocessing"
)

type PageScraper interface {
	ScrapePage(ctx context.Context, rawURL string) (ProductPage, error)
	ParsePage(sourceURL, rawHTML string) (ProductPage, error)
	FetchImage(ctx context.Context, rawURL string) ([]byte, string, error)
}

type ProductExtractor interface {
	ExtractProduct(ctx context.Context, pageText string) (ai.ProductExtract, error)
}

type ProductImportService struct {
	logger     *slog.Logger
	scraper    PageScraper
	extractor  ProductExtractor
	photos     ImageStorage
	items      ItemStore
	jobs       ItemUploadStore
	dispatcher ImportJobDispatcher
	outfits    OutfitItemAppender
}

type NewProductImportServiceInput struct {
	Logger     *slog.Logger
	Scraper    PageScraper
	Extractor  ProductExtractor
	Photos     ImageStorage
	Items      ItemStore
	Jobs       ItemUploadStore
	Dispatcher ImportJobDispatcher
	Outfits    OutfitItemAppender
}

func NewProductImportService(input NewProductImportServiceInput) *ProductImportService {
	return &ProductImportService{
		logger:     input.Logger,
		scraper:    input.Scraper,
		extractor:  input.Extractor,
		photos:     input.Photos,
		items:      input.Items,
		jobs:       input.Jobs,
		dispatcher: input.Dispatcher,
		outfits:    input.Outfits,
	}
}

func (s *ProductImportService) Preview(ctx context.Context, rawURL string) (ProductLinkPreview, error) {
	page, err := s.scraper.ScrapePage(ctx, rawURL)
	if err != nil {
		return ProductLinkPreview{}, err
	}
	return s.preview(ctx, page), nil
}

func (s *ProductImportService) PreviewPastedPage(ctx context.Context, sourceURL, rawHTML string) (ProductLinkPreview, error) {
	page, err := s.scraper.ParsePage(sourceURL, rawHTML)
	if err != nil {
		return ProductLinkPreview{}, err
	}
	return s.preview(ctx, page), nil
}

func (s *ProductImportService) preview(ctx context.Context, page ProductPage) ProductLinkPreview {
	details := page.Details
	if s.extractor != nil && !detailsComplete(details) {
		extract, err := s.extractor.ExtractProduct(ctx, page.Text)
		if err != nil {
			s.logger.WarnContext(ctx, "failed to extract product with ai", "error", err)
		} else {
			mergeProductExtract(&details, extract)
		}
	}
	return ProductLinkPreview{Details: details}
}

func (s *ProductImportService) Create(ctx context.Context, userID uuid.UUID, input CreateItemFromLinkInput) (Item, error) {
	if input.Name == "" || input.Category == "" {
		return Item{}, ErrInvalidItem
	}
	materials, err := NormalizeMaterials(input.Materials)
	if err != nil {
		return Item{}, err
	}
	input.Materials = materials

	imageURL, err := s.storeImage(ctx, userID, input)
	if err != nil {
		return Item{}, err
	}

	item, err := s.items.CreateItem(ctx, userID, CreateItemInput{
		Name:           input.Name,
		Description:    input.Description,
		Category:       input.Category,
		Brand:          input.Brand,
		Color:          input.Color,
		ImageURL:       imageURL,
		Price:          input.Price,
		SourceURL:      input.SourceURL,
		Materials:      input.Materials,
		WashingDetails: input.WashingDetails,
	})
	if err != nil {
		return Item{}, fmt.Errorf("failed to create item: %w", err)
	}
	return item, nil
}

func (s *ProductImportService) storeImage(ctx context.Context, userID uuid.UUID, input CreateItemFromLinkInput) (string, error) {
	data := input.ImageData
	if data == nil {
		if input.ImageURL == "" {
			return "", nil
		}
		fetched, _, err := s.scraper.FetchImage(ctx, input.ImageURL)
		if err != nil {
			return "", fmt.Errorf("failed to fetch product image: %w", err)
		}
		data = fetched
	}

	processed, err := imageprocessing.ProcessImage(data)
	if err != nil {
		if input.ImageData != nil {
			return "", fmt.Errorf("failed to process uploaded image: %w", err)
		}
		processed = data
	}
	media := imageprocessing.DetectMedia(processed)
	key := fmt.Sprintf("items/%s/%s%s", userID.String(), uuid.Must(uuid.NewV7()).String(), media.Extension)
	if err := s.photos.UploadImage(ctx, userID, processed, key, media.ContentType); err != nil {
		return "", fmt.Errorf("failed to upload product image: %w", err)
	}
	return imageProxyURLOrEmpty(key), nil
}

func (s *ProductImportService) ListMaterialSuggestions(ctx context.Context) ([]string, error) {
	used, err := s.items.ListMaterialNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list material names: %w", err)
	}
	return mergeMaterialNames(CommonMaterials, used), nil
}

func detailsComplete(d ProductDetails) bool {
	return d.Title != "" && d.Brand != "" && d.Category != "" && d.Color != "" && d.Description != "" && len(d.Materials) > 0
}

func mergeProductExtract(d *ProductDetails, e ai.ProductExtract) {
	if d.Title == "" && e.Name != "" {
		d.Title = e.Name
	}
	if d.Brand == "" && e.Brand != "" {
		d.Brand = e.Brand
	}
	if d.Category == "" && e.Category != "" {
		d.Category = e.Category
	}
	if d.Color == "" && e.Color != "" {
		d.Color = e.Color
	}
	if d.Description == "" && e.Description != "" {
		d.Description = e.Description
	}
	if d.WashingDetails == "" && e.WashingDetails != "" {
		d.WashingDetails = e.WashingDetails
	}
	if len(d.Materials) == 0 && len(e.Materials) > 0 {
		materials := make([]Material, len(e.Materials))
		for i, m := range e.Materials {
			materials[i] = Material{Name: m.Name, Percent: m.Percent, Part: m.Part}
		}
		d.Materials = SanitizeMaterials(materials)
	}
}
