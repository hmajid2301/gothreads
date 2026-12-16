package service_test

import (
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	handlermocks "gothreads/internal/transport/http/handlers/mocks"
)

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
