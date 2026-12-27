package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/colours"
	"gothreads/internal/service/formality"
)

var (
	ErrInvalidWant           = errors.New("invalid wishlist entry")
	ErrWantPriceUnavailable  = errors.New("wishlist price unavailable")
	ErrWantSizeNeedsCategory = errors.New("wishlist size needs a category")
	ErrInvalidWantStyle      = errors.New("invalid wishlist colour or formality")
	ErrInvalidWantCategory   = fmt.Errorf("category must be one of: %s", strings.Join(ItemCategories, ", "))
)

type WantKind string

const (
	WantStyle   WantKind = "style"
	WantProduct WantKind = "product"
)

type Want struct {
	ID          uuid.UUID
	Kind        WantKind
	Name, Notes string
	Brand       string
	Category    string
	Swatch      string
	Formality   string
	Size        *Size
	FitLine     string
	Links       []WantLink
	PhotoIDs    []uuid.UUID
}

type WantLink struct {
	ID              uuid.UUID
	URL, Title      string
	Brand           string
	PhotoIDs        []uuid.UUID
	Price           *Money
	CheckedAt       *time.Time
	HasPreviewImage bool
}

type CreateWantInput struct {
	Kind              WantKind
	Name, Notes, URL  string
	Brand, Category   string
	Swatch, Formality string
	Size             *Size
	CandidateURLs    []string
	Photo            *WantLinkImage
}

type UpdateWantInput struct {
	ID                uuid.UUID
	Name, Notes, URL  string
	Brand, Category   string
	Swatch, Formality string
	Size             *Size
}

type MySizeLister interface {
	ListMySizes(context.Context) ([]MySize, error)
}

type AddWantLinkInput struct {
	WantID uuid.UUID
	URL    string
}

type AddWantLinksInput struct {
	WantID uuid.UUID
	URLs   []string
}

type WantLinkKey struct{ WantID, LinkID uuid.UUID }

type WantPhotoKey struct {
	WantID, PhotoID uuid.UUID
	LinkID          *uuid.UUID
}

type AddWantPhotoInput struct {
	WantID uuid.UUID
	LinkID *uuid.UUID
	Image  WantLinkImage
}

type SetWantLinkBrandInput struct {
	Key   WantLinkKey
	Brand string
}

type WantLinkImage struct {
	Data        []byte
	ContentType string
}

type SetWantLinkPreviewInput struct {
	Key        WantLinkKey
	URL, Title string
	Brand      string
	Price      *Money
	Image      *WantLinkImage
}

type SetWantLinkPriceInput struct {
	Key   WantLinkKey
	URL   string
	Price Money
}

type FillWantDetailsInput struct {
	ID                uuid.UUID
	Name, Placeholder string
	Brand, Category   string
	Swatch            string
	Size              *Size
}

type WishlistStore interface {
	GetWant(context.Context, uuid.UUID) (Want, error)
	FillWantDetails(context.Context, FillWantDetailsInput) error
	ListWants(context.Context) ([]Want, error)
	CreateWant(context.Context, CreateWantInput) (Want, error)
	UpdateWant(context.Context, UpdateWantInput) error
	DeleteWant(context.Context, uuid.UUID) error
	AddWantLink(context.Context, AddWantLinkInput) error
	AddWantLinks(context.Context, AddWantLinksInput) ([]WantLink, error)
	RemoveWantLink(context.Context, WantLinkKey) error
	GetWantLink(context.Context, WantLinkKey) (WantLink, error)
	GetWantLinkImage(context.Context, WantLinkKey) (WantLinkImage, error)
	SetWantLinkPreview(context.Context, SetWantLinkPreviewInput) error
	SetWantLinkPrice(context.Context, SetWantLinkPriceInput) error
	SetWantLinkBrand(context.Context, SetWantLinkBrandInput) error
	AddWantPhoto(context.Context, AddWantPhotoInput) (uuid.UUID, error)
	GetWantPhoto(context.Context, WantPhotoKey) (WantLinkImage, error)
	RemoveWantPhoto(context.Context, WantPhotoKey) error
}

type WishlistProductReader interface {
	Scrape(context.Context, string) (ProductDetails, error)
}

type WishlistImageReader interface {
	FetchImage(context.Context, string) ([]byte, string, error)
}

type WishlistService struct {
	store   WishlistStore
	reader  WishlistProductReader
	images  WishlistImageReader
	mySizes MySizeLister
	logger  *slog.Logger
}

type NewWishlistServiceInput struct {
	Store   WishlistStore
	Reader  WishlistProductReader
	Images  WishlistImageReader
	MySizes MySizeLister
	Logger  *slog.Logger
}

func NewWishlistService(in NewWishlistServiceInput) *WishlistService {
	logger := in.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &WishlistService{store: in.Store, reader: in.Reader, images: in.Images, mySizes: in.MySizes, logger: logger}
}

func (s *WishlistService) MySizes(ctx context.Context) ([]MySize, error) {
	mine, err := s.mySizes.ListMySizes(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list my sizes: %w", err)
	}
	return mine, nil
}

func (s *WishlistService) CreateWant(ctx context.Context, in CreateWantInput) (Want, error) {
	if err := validateWantStyle(in.Swatch, in.Formality); err != nil {
		return Want{}, err
	}
	brand, size, err := normalizeWantDetails(normalizeWantDetailsInput{Brand: in.Brand, Category: in.Category, Size: in.Size})
	if err != nil {
		return Want{}, err
	}
	in.Brand, in.Size = brand, size
	want, err := s.store.CreateWant(ctx, in)
	if err != nil {
		return Want{}, err
	}
	if len(in.CandidateURLs) > 0 {
		s.previewLinks(ctx, want.ID, want.Links)
	}
	return want, nil
}

func (s *WishlistService) UpdateWant(ctx context.Context, in UpdateWantInput) error {
	if err := validateWantStyle(in.Swatch, in.Formality); err != nil {
		return err
	}
	brand, size, err := normalizeWantDetails(normalizeWantDetailsInput{Brand: in.Brand, Category: in.Category, Size: in.Size})
	if err != nil {
		return err
	}
	in.Brand, in.Size = brand, size
	return s.store.UpdateWant(ctx, in)
}

func (s *WishlistService) DeleteWant(ctx context.Context, id uuid.UUID) error {
	return s.store.DeleteWant(ctx, id)
}

func validateWantStyle(swatch, level string) error {
	if swatch != "" && !colours.Valid(swatch) {
		return fmt.Errorf("%w: unknown swatch %q", ErrInvalidWantStyle, swatch)
	}
	if _, ok := formality.Rank(level); level != "" && !ok {
		return fmt.Errorf("%w: unknown formality %q", ErrInvalidWantStyle, level)
	}
	return nil
}

type normalizeWantDetailsInput struct {
	Brand    string
	Category string
	Size     *Size
}

func normalizeWantDetails(in normalizeWantDetailsInput) (string, *Size, error) {
	brand, category, size := strings.TrimSpace(in.Brand), in.Category, in.Size
	if category != "" && !slices.Contains(ItemCategories, category) {
		return "", nil, fmt.Errorf("%w, not %q", ErrInvalidWantCategory, category)
	}
	if size == nil {
		return brand, nil, nil
	}
	if category == "" {
		return "", nil, ErrWantSizeNeedsCategory
	}
	normalized, err := NormalizeSize(category, *size)
	if err != nil {
		return "", nil, err
	}
	return brand, &normalized, nil
}

func (s *WishlistService) CheckPrice(ctx context.Context, key WantLinkKey) error {
	link, err := s.store.GetWantLink(ctx, key)
	if err != nil {
		return fmt.Errorf("failed to resolve wishlist link: %w", err)
	}
	details, err := s.reader.Scrape(ctx, link.URL)
	if err != nil {
		return fmt.Errorf("failed to read wishlist price: %w: %w", ErrWantPriceUnavailable, err)
	}
	if link.CheckedAt == nil {
		s.fillWantDetails(ctx, key.WantID, details)
	}
	if details.Price == nil {
		return ErrWantPriceUnavailable
	}
	return s.store.SetWantLinkPrice(ctx, SetWantLinkPriceInput{Key: key, URL: link.URL, Price: *details.Price})
}

func (s *WishlistService) fillWantDetails(ctx context.Context, id uuid.UUID, details ProductDetails) {
	want, err := s.store.GetWant(ctx, id)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to load want for pre-fill", "error", err)
		return
	}
	s.FillFromProduct(ctx, want, details)
}

func (s *WishlistService) GetWant(ctx context.Context, id uuid.UUID) (Want, error) {
	return s.store.GetWant(ctx, id)
}

func (s *WishlistService) FillFromProduct(ctx context.Context, want Want, details ProductDetails) {
	id := want.ID
	if want.Kind != WantProduct {
		return
	}
	if brand := truncateRunes(strings.TrimSpace(details.Brand), 100); brand != "" && len(want.Links) == 1 {
		link := want.Links[0]
		if err := s.store.SetWantLinkPreview(ctx, SetWantLinkPreviewInput{Key: WantLinkKey{WantID: id, LinkID: link.ID}, URL: link.URL, Brand: brand}); err != nil {
			s.logger.WarnContext(ctx, "failed to fill wishlist listing brand", "error", err)
		}
	}
	fill := FillWantDetailsInput{ID: id}
	if title := truncateRunes(strings.TrimSpace(details.Title), maxWantName); title != "" && isHostPlaceholder(want) {
		fill.Name, fill.Placeholder = title, want.Name
	}
	if want.Brand == "" {
		fill.Brand = strings.TrimSpace(details.Brand)
	}
	if want.Swatch == "" {
		fill.Swatch = colours.Match(details.Color)
	}
	fill.Category = want.Category
	if fill.Category == "" && want.Size == nil && slices.Contains(ItemCategories, details.Category) {
		fill.Category = details.Category
	}
	if want.Size == nil && fill.Category != "" {
		if mine, err := s.mySizes.ListMySizes(ctx); err != nil {
			s.logger.WarnContext(ctx, "failed to list my sizes for wishlist pre-fill", "error", err)
		} else if size, ok := UsualSize(mine, UsualSizeQuery{Category: fill.Category, Brand: firstNonEmpty(want.Brand, fill.Brand)}); ok {
			fill.Size = &size
		}
	}
	if fill.Name == "" && fill.Brand == "" && fill.Swatch == "" && fill.Size == nil && (want.Category != "" || fill.Category == "") {
		return
	}
	if err := s.store.FillWantDetails(ctx, fill); err != nil {
		s.logger.WarnContext(ctx, "failed to pre-fill want details", "error", err)
	}
}

const maxWantName = 120

func WantHostName(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

func isHostPlaceholder(want Want) bool {
	for _, link := range want.Links {
		if host := WantHostName(link.URL); host != "" && host == want.Name {
			return true
		}
	}
	return false
}
