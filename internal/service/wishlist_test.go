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
			err := service.NewWishlistService(store, reader).CheckPrice(ctx, key)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}
