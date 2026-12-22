package service_test

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitItemService_SuggestSwatch(t *testing.T) {
	t.Parallel()

	owner := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	coverKey := fmt.Sprintf("items/%s/cover.png", owner)
	cover := fmt.Sprintf("/images/%s", coverKey)

	tests := []struct {
		name     string
		item     db.Item
		getErr   error
		readErr  error
		aiSwatch string
		aiErr    error
		want     string
		wantErr  error
	}{
		{name: "keyword match skips the ai", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", Color: itemPtr("Navy blue"), ImageUrl: &cover}, want: "Navy"},
		{name: "asks the ai about the cover", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", Color: itemPtr("Sky"), ImageUrl: &cover}, aiSwatch: "Light blue", want: "Light blue"},
		{name: "ai failure", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", ImageUrl: &cover}, aiErr: assert.AnError, wantErr: service.ErrSwatchUnavailable},
		{name: "cover unreadable", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", ImageUrl: &cover}, readErr: assert.AnError, wantErr: service.ErrSwatchUnavailable},
		{name: "no cover", item: db.Item{ID: itemID, UserID: owner, Name: "Tee"}, wantErr: service.ErrSwatchUnavailable},
		{name: "someone else's item", item: db.Item{ID: itemID, UserID: uuid.Must(uuid.NewV7()), Name: "Tee", ImageUrl: &cover}, wantErr: service.ErrItemNotFound},
		{name: "missing item", getErr: pgx.ErrNoRows, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			photos := mocks.NewMockImageStorage(t)
			swatches := mocks.NewMockSwatchSuggester(t)
			svc := service.NewItemService(service.NewItemServiceInput{
				Logger:  slog.New(slog.DiscardHandler),
				Queries: store,
				Images:  service.ItemImagePipeline{Storage: photos},
				AI:      service.ItemAI{Swatches: swatches},
			})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			if tt.getErr != nil {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, tt.getErr)
			} else {
				expectItemWithPhotos(store, tt.item, nil)
			}
			if tt.wantErr == nil && tt.aiSwatch != "" || tt.aiErr != nil || tt.readErr != nil {
				photos.EXPECT().GetImage(mock.Anything, coverKey).Return(testPNG, "image/png", tt.readErr)
			}
			if tt.aiSwatch != "" || tt.aiErr != nil {
				swatches.EXPECT().SuggestSwatch(mock.Anything, mock.MatchedBy(func(in ai.SwatchInput) bool {
					return in.Name == "Tee" && in.Photo.Base64 != ""
				})).Return(tt.aiSwatch, tt.aiErr)
			}

			got, err := svc.SuggestSwatch(ctx, itemID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_CreateItemSwatch(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		color  string
		swatch string
		want   *string
	}{
		{name: "picked swatch wins", color: "Navy", swatch: "Stripes", want: itemPtr("Stripes")},
		{name: "keyword match fills a blank swatch", color: "Off white", want: itemPtr("White")},
		{name: "invalid swatch falls back to the keyword match", color: "Charcoal", swatch: "Teal", want: itemPtr("Grey")},
		{name: "no match stays blank", color: "Redwood"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			svc := service.NewItemService(service.NewItemServiceInput{Logger: slog.New(slog.DiscardHandler), Queries: store})
			store.EXPECT().CreateItem(mock.Anything, mock.MatchedBy(func(p db.CreateItemParams) bool {
				return assert.ObjectsAreEqual(tt.want, p.ColorSwatch)
			})).Return(db.Item{ID: uuid.Must(uuid.NewV7())}, nil)

			_, err := svc.CreateItem(t.Context(), userID, service.CreateItemInput{Name: "Tee", Category: "Tops", Color: tt.color, ColorSwatch: tt.swatch})

			require.NoError(t, err)
		})
	}
}

func TestUnitItemService_UpdateItemSwatch(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		swatch string
		want   *string
	}{
		{name: "saves a listed swatch", swatch: "Light blue", want: itemPtr("Light blue")},
		{name: "blank clears it even when the colour matches", swatch: ""},
		{name: "drops an unlisted swatch", swatch: "Teal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			svc := service.NewItemService(service.NewItemServiceInput{Logger: slog.New(slog.DiscardHandler), Queries: store})
			store.EXPECT().UpdateItem(mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
				return assert.ObjectsAreEqual(tt.want, p.ColorSwatch)
			})).Return(db.Item{ID: itemID}, nil)

			_, err := svc.UpdateItem(t.Context(), itemID, service.UpdateItemInput{Name: "Tee", Category: "Tops", Color: "Navy", ColorSwatch: tt.swatch})

			require.NoError(t, err)
		})
	}
}
