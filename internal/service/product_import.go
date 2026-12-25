package service

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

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
	embeds       ItemEmbedEnqueuer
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
	key := ItemImageKey(userID, media.Extension)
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
	return d.Title != "" && d.Brand != "" && d.Category != "" && d.Color != "" && d.Description != "" && len(d.CareInstructions) > 0 && materialsComplete(d.Materials) && d.Formality != ""
}

func materialsComplete(materials []Material) bool {
	if len(materials) == 0 {
		return false
	}
	totals := make(map[string]int)
	for _, material := range materials {
		if material.Percent == nil {
			return false
		}
		totals[strings.ToLower(material.Part)] += *material.Percent
	}
	for _, total := range totals {
		if total != 100 {
			return false
		}
	}
	return true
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
	if d.Formality == "" {
		d.Formality, _ = ParseFormality(e.Formality)
	}
	if d.Pattern == "" {
		d.Pattern, _ = ParsePattern(e.Pattern)
	}
	d.Materials = enrichProductMaterials(d.Materials, materialsFromAI(e.Materials))
}

func enrichProductMaterials(existing, extracted []Material) []Material {
	for _, row := range extracted {
		clean := SanitizeMaterials([]Material{row})
		if len(clean) == 0 {
			continue
		}
		material := clean[0]
		match := slices.IndexFunc(existing, func(current Material) bool {
			return materialKey(current) == materialKey(material)
		})
		if match < 0 && material.Part != "" {
			match = slices.IndexFunc(existing, func(current Material) bool {
				return current.Part == "" && current.Percent == nil && strings.EqualFold(current.Name, material.Name)
			})
		}
		candidate := slices.Clone(existing)
		if match >= 0 {
			current := &candidate[match]
			if current.Part == "" {
				current.Part = material.Part
			}
			if current.Percent == nil {
				current.Percent = material.Percent
			}
		} else {
			if material.Part == "" && slices.ContainsFunc(existing, func(current Material) bool {
				return strings.EqualFold(current.Name, material.Name)
			}) {
				continue
			}
			candidate = append(candidate, material)
		}
		if normalized, err := NormalizeMaterials(candidate); err == nil {
			existing = normalized
		}
	}
	return existing
}

func materialsFromAI(extracted []ai.ProductMaterial) []Material {
	materials := make([]Material, len(extracted))
	for i, m := range extracted {
		materials[i] = Material{Name: m.Name, Percent: m.Percent, Part: m.Part}
	}
	return materials
}
