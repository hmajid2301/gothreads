package service_test

import (
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitItemService_ListRetailers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		rows    []string
		err     error
		want    []string
		wantErr string
	}{
		{name: "returns retailers", rows: []string{"Arket", "Selfridges"}, want: []string{"Arket", "Selfridges"}},
		{name: "wraps store errors", err: errors.New("db down"), wantErr: "failed to list retailers"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().ListRetailers(mock.Anything).Return(tt.rows, tt.err)

			got, err := svc.ListRetailers(t.Context())

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_RetailerParams(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		retailer string
		want     *string
	}{
		{name: "trims", retailer: "  Selfridges ", want: itemPtr("Selfridges")},
		{name: "blank is null", retailer: "   ", want: nil},
		{name: "empty is null", retailer: "", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			created, err := service.ItemInsertParams(uuid.Must(uuid.NewV7()), service.CreateItemInput{Name: "Tee", Category: "Tops", Retailer: tt.retailer})
			require.NoError(t, err)
			assert.Equal(t, tt.want, created.Retailer)

			svc, store, _, _, _, _, _ := newTestItemService(t)
			itemID := uuid.Must(uuid.NewV7())
			store.EXPECT().UpdateItem(mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
				return assert.ObjectsAreEqual(tt.want, p.Retailer)
			})).Return(db.Item{ID: itemID, Name: "Tee", Category: "Tops", Retailer: tt.want}, nil)

			_, err = svc.UpdateItem(t.Context(), itemID, service.UpdateItemInput{Name: "Tee", Category: "Tops", Retailer: tt.retailer})
			require.NoError(t, err)
		})
	}
}
