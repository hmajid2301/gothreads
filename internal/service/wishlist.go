package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrInvalidWant           = errors.New("invalid wishlist entry")
	ErrWantPriceUnavailable  = errors.New("wishlist price unavailable")
	ErrWantSizeNeedsCategory = errors.New("wishlist size needs a category")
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
	Size        *Size
	Links       []WantLink
}

type WantLink struct {
	ID        uuid.UUID
	URL       string
	Price     *Money
	CheckedAt *time.Time
}

type CreateWantInput struct {
	Kind             WantKind
	Name, Notes, URL string
	Brand, Category  string
	Size             *Size
}

type UpdateWantInput struct {
	ID               uuid.UUID
	Name, Notes, URL string
	Brand, Category  string
	Size             *Size
}

type MySizeLister interface {
	ListMySizes(context.Context) ([]MySize, error)
}

type AddWantLinkInput struct {
	WantID uuid.UUID
	URL    string
}

type WantLinkKey struct{ WantID, LinkID uuid.UUID }

type SetWantLinkPriceInput struct {
	Key   WantLinkKey
	URL   string
	Price Money
}

type WishlistStore interface {
	ListWants(context.Context) ([]Want, error)
	CreateWant(context.Context, CreateWantInput) (Want, error)
	UpdateWant(context.Context, UpdateWantInput) error
	DeleteWant(context.Context, uuid.UUID) error
	AddWantLink(context.Context, AddWantLinkInput) error
	RemoveWantLink(context.Context, WantLinkKey) error
	GetWantLink(context.Context, WantLinkKey) (WantLink, error)
	SetWantLinkPrice(context.Context, SetWantLinkPriceInput) error
}

type WishlistProductReader interface {
	Scrape(context.Context, string) (ProductDetails, error)
}

type WishlistService struct {
	store   WishlistStore
	reader  WishlistProductReader
	mySizes MySizeLister
	logger  *slog.Logger
}

type NewWishlistServiceInput struct {
	Store   WishlistStore
	Reader  WishlistProductReader
	MySizes MySizeLister
	Logger  *slog.Logger
}

func NewWishlistService(in NewWishlistServiceInput) *WishlistService {
	logger := in.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &WishlistService{store: in.Store, reader: in.Reader, mySizes: in.MySizes, logger: logger}
}

func (s *WishlistService) MySizes(ctx context.Context) ([]MySize, error) {
	mine, err := s.mySizes.ListMySizes(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list my sizes: %w", err)
	}
	return mine, nil
}

func (s *WishlistService) CreateWant(ctx context.Context, in CreateWantInput) (Want, error) {
	if in.Kind == WantProduct && in.URL != "" {
		s.prefillWant(ctx, &in)
	}
	brand, size, err := normalizeWantDetails(normalizeWantDetailsInput{Brand: in.Brand, Category: in.Category, Size: in.Size})
	if err != nil {
		return Want{}, err
	}
	in.Brand, in.Size = brand, size
	return s.store.CreateWant(ctx, in)
}

func (s *WishlistService) UpdateWant(ctx context.Context, in UpdateWantInput) error {
	brand, size, err := normalizeWantDetails(normalizeWantDetailsInput{Brand: in.Brand, Category: in.Category, Size: in.Size})
	if err != nil {
		return err
	}
	in.Brand, in.Size = brand, size
	return s.store.UpdateWant(ctx, in)
}

type normalizeWantDetailsInput struct {
	Brand    string
	Category string
	Size     *Size
}

func normalizeWantDetails(in normalizeWantDetailsInput) (string, *Size, error) {
	brand, category, size := strings.TrimSpace(in.Brand), in.Category, in.Size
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
	if details.Price == nil {
		return ErrWantPriceUnavailable
	}
	return s.store.SetWantLinkPrice(ctx, SetWantLinkPriceInput{Key: key, URL: link.URL, Price: *details.Price})
}

func (s *WishlistService) prefillWant(ctx context.Context, in *CreateWantInput) {
	if details, err := s.reader.Scrape(ctx, in.URL); err != nil {
		s.logger.WarnContext(ctx, "failed to read product page for wishlist pre-fill", "url", in.URL, "error", err)
	} else {
		if strings.TrimSpace(in.Brand) == "" {
			in.Brand = details.Brand
		}
		if in.Size == nil && in.Category == "" && slices.Contains(ItemCategories, details.Category) {
			in.Category = details.Category
		}
	}
	if in.Size != nil || in.Category == "" {
		return
	}
	mine, err := s.mySizes.ListMySizes(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "failed to list my sizes for wishlist pre-fill", "error", err)
		return
	}
	if size, ok := UsualSize(mine, UsualSizeQuery{Category: in.Category, Brand: strings.TrimSpace(in.Brand)}); ok {
		in.Size = &size
	}
}
