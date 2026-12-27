package service_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	handlermocks "gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWishlistCandidatePreviewDoesNotWaitForOneWorker(t *testing.T) {
	ctx := t.Context()
	store, reader := mocks.NewMockWishlistStore(t), handlermocks.NewMockProductScraper(t)
	in := service.AddWantLinksInput{WantID: uuid.Must(uuid.NewV7())}
	links := []service.WantLink{
		{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/slow"},
		{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/2"},
		{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/3"},
		{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/4"},
		{ID: uuid.Must(uuid.NewV7()), URL: "https://shop.example/5"},
	}
	for _, link := range links {
		in.URLs = append(in.URLs, link.URL)
	}
	fifthStarted := make(chan struct{})
	store.EXPECT().AddWantLinks(ctx, in).Return(links, nil).Once()
	reader.EXPECT().Scrape(mock.Anything, links[0].URL).Run(func(fetchCtx context.Context, _ string) {
		select {
		case <-fifthStarted:
		case <-fetchCtx.Done():
		}
	}).Return(service.ProductDetails{}, service.ErrProductPageTimeout).Once()
	for _, link := range links[1:4] {
		reader.EXPECT().Scrape(mock.Anything, link.URL).Return(service.ProductDetails{}, service.ErrProductPageBlocked).Once()
	}
	reader.EXPECT().Scrape(mock.Anything, links[4].URL).Run(func(_ context.Context, _ string) { close(fifthStarted) }).
		Return(service.ProductDetails{Title: "Fifth listing"}, nil).Once()
	store.EXPECT().SetWantLinkPreview(ctx, service.SetWantLinkPreviewInput{
		Key: service.WantLinkKey{WantID: in.WantID, LinkID: links[4].ID}, URL: links[4].URL, Title: "Fifth listing",
	}).Return(nil).Once()
	svc := service.NewWishlistService(service.NewWishlistServiceInput{Store: store, Reader: reader})
	require.NoError(t, svc.AddLinks(ctx, in))
}

func TestUnitWishlistCandidatePreview(t *testing.T) {
	const imageURL = "https://cdn.example/trousers.png"
	for _, tt := range []struct {
		name       string
		validImage bool
	}{
		{"readable candidate and blocked sibling", true},
		{"invalid image retains candidate title", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			store, reader, images := mocks.NewMockWishlistStore(t), handlermocks.NewMockProductScraper(t), mocks.NewMockPageScraper(t)
			links := []service.WantLink{
				{ID: uuid.Must(uuid.NewV7()), URL: "https://www.vinted.co.uk/items/2-trousers"},
				{ID: uuid.Must(uuid.NewV7()), URL: "https://www.vinted.co.uk/items/1-trousers"},
			}
			in := service.AddWantLinksInput{WantID: uuid.Must(uuid.NewV7()), URLs: []string{links[0].URL, links[1].URL}}
			saved := store.EXPECT().AddWantLinks(ctx, in).Return(links, nil).Once()
			reader.EXPECT().Scrape(mock.Anything, links[0].URL).Return(service.ProductDetails{Title: "Wool trousers", ImageURLs: []string{imageURL}}, nil).NotBefore(saved).Once()
			reader.EXPECT().Scrape(mock.Anything, links[1].URL).Return(service.ProductDetails{}, service.ErrProductPageBlocked).NotBefore(saved).Once()
			data := []byte("not an image")
			if tt.validImage {
				var buf bytes.Buffer
				require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 640, 480))))
				data = buf.Bytes()
			}
			images.EXPECT().FetchImage(mock.Anything, imageURL).Return(data, "image/png", nil).Once()
			store.EXPECT().SetWantLinkPreview(ctx, mock.MatchedBy(func(preview service.SetWantLinkPreviewInput) bool {
				if preview.Key != (service.WantLinkKey{WantID: in.WantID, LinkID: links[0].ID}) || preview.URL != links[0].URL || preview.Title != "Wool trousers" || preview.Price != nil {
					return false
				}
				if !tt.validImage {
					return preview.Image == nil
				}
				if preview.Image == nil {
					return false
				}
				cfg, format, err := image.DecodeConfig(bytes.NewReader(preview.Image.Data))
				return err == nil && format == "jpeg" && cfg.Width == 320 && cfg.Height == 240
			})).Return(nil).Once()
			svc := service.NewWishlistService(service.NewWishlistServiceInput{Store: store, Reader: reader, Images: images})
			require.NoError(t, svc.AddLinks(ctx, in))
		})
	}
}

func TestUnitWishlistCheckPrice(t *testing.T) {
	key := service.WantLinkKey{WantID: uuid.Must(uuid.NewV7()), LinkID: uuid.Must(uuid.NewV7())}
	link := service.WantLink{ID: key.LinkID, URL: "https://shop.example/loafers"}
	price := service.Money{Minor: 7500, Currency: "GBP"}
	for _, tt := range []struct {
		name                          string
		lookupErr, scrapeErr, wantErr error
		reported                      *service.Money
	}{
		{name: "valid price", reported: &price},
		{name: "no price", wantErr: service.ErrWantPriceUnavailable},
		{name: "unreadable shop", scrapeErr: errors.New("unreadable"), wantErr: service.ErrWantPriceUnavailable},
		{name: "missing link", lookupErr: service.ErrNotFound, wantErr: service.ErrNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := mocks.NewMockWishlistStore(t)
			reader := handlermocks.NewMockProductScraper(t)
			ctx := t.Context()
			store.EXPECT().GetWantLink(ctx, key).Return(link, tt.lookupErr).Once()
			if tt.lookupErr == nil && tt.scrapeErr == nil {
				store.EXPECT().GetWant(ctx, key.WantID).Return(service.Want{Category: "Shoes", Size: &service.Size{System: service.SizeUK, Value: "9"}}, nil).Once()
			}
			if tt.lookupErr == nil {
				reader.EXPECT().Scrape(ctx, link.URL).Return(service.ProductDetails{Price: tt.reported}, tt.scrapeErr).Once()
			}
			if tt.reported != nil {
				store.EXPECT().SetWantLinkPrice(ctx, service.SetWantLinkPriceInput{Key: key, URL: link.URL, Price: price}).Return(nil).Once()
			}
			err := service.NewWishlistService(service.NewWishlistServiceInput{Store: store, Reader: reader}).CheckPrice(ctx, key)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestUnitWishlistWantDetails(t *testing.T) {
	uk9 := &service.Size{System: service.SizeUK, Value: "9"}
	for _, tt := range []struct {
		name      string
		category  string
		brand     string
		size      *service.Size
		wantBrand string
		wantErr   error
	}{
		{name: "size without category", size: uk9, wantErr: service.ErrWantSizeNeedsCategory},
		{name: "system not allowed", category: "Tops", size: uk9, wantErr: service.ErrSizeSystemNotAllowed},
		{name: "brand trimmed", category: "Shoes", brand: "  Nike ", size: uk9, wantBrand: "Nike"},
		{name: "no size", category: "Shoes", brand: "Nike", wantBrand: "Nike"},
		{name: "unknown category without size", category: "Knitwear", wantErr: service.ErrInvalidWantCategory},
		{name: "lowercase category", category: "tops", wantErr: service.ErrInvalidWantCategory},
		{name: "unknown category with size", category: "Knitwear", size: uk9, wantErr: service.ErrInvalidWantCategory},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			store := mocks.NewMockWishlistStore(t)
			svc := service.NewWishlistService(service.NewWishlistServiceInput{Store: store})
			if tt.wantErr == nil {
				store.EXPECT().CreateWant(ctx, service.CreateWantInput{Kind: service.WantStyle, Name: "Boots", Brand: tt.wantBrand, Category: tt.category, Size: tt.size}).Return(service.Want{}, nil).Once()
				store.EXPECT().UpdateWant(ctx, service.UpdateWantInput{Name: "Boots", Brand: tt.wantBrand, Category: tt.category, Size: tt.size}).Return(nil).Once()
			}
			_, err := svc.CreateWant(ctx, service.CreateWantInput{Kind: service.WantStyle, Name: "Boots", Brand: tt.brand, Category: tt.category, Size: tt.size})
			require.ErrorIs(t, err, tt.wantErr)
			err = svc.UpdateWant(ctx, service.UpdateWantInput{Name: "Boots", Brand: tt.brand, Category: tt.category, Size: tt.size})
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestUnitWishlistCreateWantDoesNotScrape(t *testing.T) {
	ctx := t.Context()
	store := mocks.NewMockWishlistStore(t)
	in := service.CreateWantInput{Kind: service.WantProduct, Name: "Runner", URL: "https://shop.example/runner"}
	store.EXPECT().CreateWant(ctx, in).Return(service.Want{}, nil).Once()
	svc := service.NewWishlistService(service.NewWishlistServiceInput{Store: store, Reader: handlermocks.NewMockProductScraper(t), MySizes: mocks.NewMockMySizeLister(t)})
	_, err := svc.CreateWant(ctx, in)
	require.NoError(t, err)
}

func TestUnitWishlistCheckPricePrefill(t *testing.T) {
	uk9 := service.Size{System: service.SizeUK, Value: "9"}
	uk10 := service.Size{System: service.SizeUK, Value: "10"}
	price := service.Money{Minor: 7500, Currency: "GBP"}
	mine := []service.MySize{{Category: "Shoes", Brand: "Nike", Size: uk9}}
	page := service.ProductDetails{Brand: "Nike", Category: "Shoes", Price: &price}
	noPrice := service.ProductDetails{Brand: "Nike", Category: "Shoes"}
	titled := service.ProductDetails{Title: " Nike Pegasus 41 ", Brand: "Nike", Category: "Shoes", Price: &price}
	navy := service.ProductDetails{Brand: "Nike", Category: "Shoes", Color: "Midnight navy", Price: &price}
	checkedAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name       string
		want       service.Want
		checkedAt  *time.Time
		skipsWant  bool
		details    service.ProductDetails
		listErr    error
		fill       *service.FillWantDetailsInput
		listsSizes bool
		wantErr    error
	}{
		{
			name: "fills brand category and usual size", details: page, listsSizes: true,
			want: service.Want{Kind: service.WantProduct},
			fill: &service.FillWantDetailsInput{Brand: "Nike", Category: "Shoes", Size: &uk9},
		},
		{
			name: "existing brand category and size untouched", details: page,
			want: service.Want{Kind: service.WantProduct, Brand: "Adidas", Category: "Shoes", Size: &uk10},
		},
		{
			name: "no price still fills then errors", details: noPrice, listsSizes: true,
			want: service.Want{Kind: service.WantProduct},
			fill: &service.FillWantDetailsInput{Brand: "Nike", Category: "Shoes", Size: &uk9}, wantErr: service.ErrWantPriceUnavailable,
		},
		{
			name: "list sizes failure still saves price", details: page, listsSizes: true, listErr: errors.New("boom"),
			want: service.Want{Kind: service.WantProduct},
			fill: &service.FillWantDetailsInput{Brand: "Nike", Category: "Shoes"},
		},
		{
			name: "existing category gets usual size", details: page, listsSizes: true,
			want: service.Want{Kind: service.WantProduct, Brand: "Nike", Category: "Shoes"},
			fill: &service.FillWantDetailsInput{Category: "Shoes", Size: &uk9},
		},
		{
			name: "style want is never pre-filled but price saved", details: page,
			want: service.Want{Kind: service.WantStyle, Name: "Jacket"},
		},
		{
			name: "host placeholder name becomes the product title", details: titled, listsSizes: true,
			want: service.Want{Kind: service.WantProduct, Name: "shop.example"},
			fill: &service.FillWantDetailsInput{Name: "Nike Pegasus 41", Placeholder: "shop.example", Brand: "Nike", Category: "Shoes", Size: &uk9},
		},
		{
			name: "chosen name is kept", details: titled, listsSizes: true,
			want: service.Want{Kind: service.WantProduct, Name: "My runners"},
			fill: &service.FillWantDetailsInput{Brand: "Nike", Category: "Shoes", Size: &uk9},
		},
		{
			name: "empty swatch filled from the product colour", details: navy,
			want: service.Want{Kind: service.WantProduct, Brand: "Nike", Category: "Shoes", Size: &uk10},
			fill: &service.FillWantDetailsInput{Category: "Shoes", Swatch: "Navy"},
		},
		{
			name: "chosen swatch is kept", details: navy,
			want: service.Want{Kind: service.WantProduct, Brand: "Nike", Category: "Shoes", Size: &uk10, Swatch: "Black"},
		},
		{
			name: "rechecked link does not re-fill cleared details", details: page, checkedAt: &checkedAt, skipsWant: true,
			want: service.Want{Kind: service.WantProduct},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			key := service.WantLinkKey{WantID: uuid.Must(uuid.NewV7()), LinkID: uuid.Must(uuid.NewV7())}
			link := service.WantLink{ID: key.LinkID, URL: "https://shop.example/runner", CheckedAt: tt.checkedAt}
			store := mocks.NewMockWishlistStore(t)
			reader := handlermocks.NewMockProductScraper(t)
			lister := mocks.NewMockMySizeLister(t)
			store.EXPECT().GetWantLink(ctx, key).Return(link, nil).Once()
			reader.EXPECT().Scrape(ctx, link.URL).Return(tt.details, nil).Once()
			if !tt.skipsWant {
				stored := tt.want
				stored.ID = key.WantID
				stored.Links = []service.WantLink{link}
				store.EXPECT().GetWant(ctx, key.WantID).Return(stored, nil).Once()
			}
			if tt.listsSizes {
				lister.EXPECT().ListMySizes(ctx).Return(mine, tt.listErr).Once()
			}
			if !tt.skipsWant && tt.want.Kind == service.WantProduct {
				store.EXPECT().SetWantLinkPreview(ctx, service.SetWantLinkPreviewInput{Key: key, URL: link.URL, Brand: "Nike"}).Return(nil).Once()
			}
			if tt.fill != nil {
				fill := *tt.fill
				fill.ID = key.WantID
				store.EXPECT().FillWantDetails(ctx, fill).Return(nil).Once()
			}
			if tt.details.Price != nil {
				store.EXPECT().SetWantLinkPrice(ctx, service.SetWantLinkPriceInput{Key: key, URL: link.URL, Price: price}).Return(nil).Once()
			}
			svc := service.NewWishlistService(service.NewWishlistServiceInput{Store: store, Reader: reader, MySizes: lister, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			require.ErrorIs(t, svc.CheckPrice(ctx, key), tt.wantErr)
		})
	}
}

func TestUnitWishlistValidatesSwatchAndFormality(t *testing.T) {
	for _, tt := range []struct {
		name    string
		in      service.CreateWantInput
		wantErr error
	}{
		{name: "empty is fine", in: service.CreateWantInput{Kind: service.WantStyle, Name: "Chinos"}},
		{name: "known values", in: service.CreateWantInput{Kind: service.WantStyle, Name: "Chinos", Swatch: "Navy", Formality: "smart_casual"}},
		{name: "unknown swatch", in: service.CreateWantInput{Kind: service.WantStyle, Name: "Chinos", Swatch: "Teal"}, wantErr: service.ErrInvalidWantStyle},
		{name: "unknown formality", in: service.CreateWantInput{Kind: service.WantStyle, Name: "Chinos", Formality: "black_tie"}, wantErr: service.ErrInvalidWantStyle},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			store := mocks.NewMockWishlistStore(t)
			if tt.wantErr == nil {
				store.EXPECT().CreateWant(ctx, tt.in).Return(service.Want{Name: tt.in.Name}, nil).Once()
			}
			svc := service.NewWishlistService(service.NewWishlistServiceInput{Store: store})

			_, err := svc.CreateWant(ctx, tt.in)
			require.ErrorIs(t, err, tt.wantErr)

			if tt.wantErr == nil {
				return
			}
			err = svc.UpdateWant(ctx, service.UpdateWantInput{Name: tt.in.Name, Swatch: tt.in.Swatch, Formality: tt.in.Formality})
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}
