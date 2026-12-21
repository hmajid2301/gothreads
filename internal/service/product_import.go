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
	logger       *slog.Logger
	scraper      PageScraper
	extractor    ProductExtractor
	photos       ImageStorage
	materials    MaterialNameReader
	transactions ItemJobCompleter
	jobs         ItemUploadStore
	dispatcher   ImportJobDispatcher
	outfits      OutfitItemAppender
	mySizes      MySizeLister
	objects      UploadObjectRecorder
}

type NewProductImportServiceInput struct {
	Logger       *slog.Logger
	Scraper      PageScraper
	Extractor    ProductExtractor
	Photos       ImageStorage
	Materials    MaterialNameReader
	Transactions ItemJobCompleter
	Jobs         ItemUploadStore
	Dispatcher   ImportJobDispatcher
	Outfits      OutfitItemAppender
	MySizes      MySizeLister
	Objects      UploadObjectRecorder
}

func NewProductImportService(input NewProductImportServiceInput) *ProductImportService {
	return &ProductImportService{
		logger:       input.Logger,
		scraper:      input.Scraper,
		extractor:    input.Extractor,
		photos:       input.Photos,
		materials:    input.Materials,
		transactions: input.Transactions,
		jobs:         input.Jobs,
		dispatcher:   input.Dispatcher,
		outfits:      input.Outfits,
		mySizes:      input.MySizes,
		objects:      input.Objects,
	}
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

type storeImageInput struct {
	userID, jobID uuid.UUID
	link          CreateItemFromLinkInput
}

func (s *ProductImportService) storeImage(ctx context.Context, in storeImageInput) (string, error) {
	userID, input := in.userID, in.link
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
	if err := s.objects.RecordUploadCandidate(ctx, in.jobID, key); err != nil {
		return "", err
	}
	if err := s.photos.UploadImage(ctx, userID, processed, key, media.ContentType); err != nil {
		return "", fmt.Errorf("failed to upload product image: %w", err)
	}
	return imageProxyURLOrEmpty(key), nil
}

func (s *ProductImportService) ListMaterialSuggestions(ctx context.Context) ([]string, error) {
	used, err := s.materials.ListMaterialNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list material names: %w", err)
	}
	return mergeMaterialNames(CommonMaterials, used), nil
}

func detailsComplete(d ProductDetails) bool {
	return d.Title != "" && d.Brand != "" && d.Category != "" && d.Color != "" && d.Description != "" && len(d.Materials) > 0 && len(d.CareInstructions) > 0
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
	if len(d.CareInstructions) == 0 {
		d.CareInstructions = e.CareInstructions
	}
	if d.WashingDetails == "" && len(d.CareInstructions) == 0 {
		d.WashingDetails = e.WashingDetails
	}
	if len(e.Materials) > 0 && !hasMaterialComposition(d.Materials) {
		materials := make([]Material, len(e.Materials))
		for i, m := range e.Materials {
			materials[i] = Material{Name: m.Name, Percent: m.Percent, Part: m.Part}
		}
		if materials = SanitizeMaterials(materials); len(d.Materials) == 0 || hasMaterialComposition(materials) {
			d.Materials = materials
		}
	}
}

func hasMaterialComposition(materials []Material) bool {
	for _, m := range materials {
		if m.Part != "" || m.Percent != nil {
			return true
		}
	}
	return false
}
