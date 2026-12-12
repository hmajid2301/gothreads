package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrInvalidWant          = errors.New("invalid wishlist entry")
	ErrWantPriceUnavailable = errors.New("wishlist price unavailable")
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
}

type UpdateWantInput struct {
	ID               uuid.UUID
	Name, Notes, URL string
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
	store  WishlistStore
	reader WishlistProductReader
}

func NewWishlistService(store WishlistStore, reader WishlistProductReader) *WishlistService {
	return &WishlistService{store: store, reader: reader}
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
