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

func TestUnitItemService_SuggestPattern(t *testing.T) {
	t.Parallel()

	owner := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	coverKey := fmt.Sprintf("items/%s/cover.png", owner)
	cover := fmt.Sprintf("/images/%s", coverKey)

	tests := []struct {
		name       string
		item       db.Item
		getErr     error
		readErr    error
		aiPattern  string
		aiErr      error
		aiExpected bool
		noAI       bool
		want       string
		wantErr    error
	}{
		{name: "asks the ai about the cover", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", Color: itemPtr("Sky"), ImageUrl: &cover}, aiPattern: "stripes", aiExpected: true, want: "stripes"},
		{name: "ai maps a label", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", ImageUrl: &cover}, aiPattern: "Polka dot", aiExpected: true, want: "polka_dot"},
		{name: "ai failure", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", ImageUrl: &cover}, aiErr: assert.AnError, aiExpected: true, wantErr: service.ErrPatternUnavailable},
		{name: "ai unknown value", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", ImageUrl: &cover}, aiPattern: "spotted", aiExpected: true, wantErr: service.ErrPatternUnavailable},
		{name: "no suggester", item: db.Item{ID: itemID, UserID: owner, Name: "Tee", ImageUrl: &cover}, noAI: true, wantErr: service.ErrPatternUnavailable},
		{name: "someone else's item", item: db.Item{ID: itemID, UserID: uuid.Must(uuid.NewV7()), Name: "Tee", ImageUrl: &cover}, wantErr: service.ErrItemNotFound},
		{name: "missing item", getErr: pgx.ErrNoRows, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			photos := mocks.NewMockImageStorage(t)
			patterner := mocks.NewMockPatternSuggester(t)
			aiInput := service.ItemAI{}
			if !tt.noAI {
				aiInput.Patterns = patterner
			}
			svc := service.NewItemService(service.NewItemServiceInput{
				Logger:  slog.New(slog.DiscardHandler),
				Queries: store,
				Images:  service.ItemImagePipeline{Storage: photos},
				AI:      aiInput,
			})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			if tt.getErr != nil {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, tt.getErr)
			} else {
				expectItemWithPhotos(store, tt.item, nil)
			}
			if tt.wantErr == nil || tt.aiExpected || tt.readErr != nil {
				photos.EXPECT().GetImage(mock.Anything, coverKey).Return(testPNG, "image/png", tt.readErr).Maybe()
			}
			if tt.aiExpected {
				patterner.EXPECT().SuggestPattern(mock.Anything, mock.MatchedBy(func(in ai.PatternInput) bool {
					return in.Name == "Tee" && in.Photo.Base64 != ""
				})).Return(tt.aiPattern, tt.aiErr)
			}

			got, err := svc.SuggestPattern(ctx, itemID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_CreateItemPattern(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		color   string
		itemName string
		pattern string
		want    *string
		wantErr error
	}{
		{name: "explicit pattern passes through", color: "Navy", itemName: "Breton Striped Tee", pattern: "stripes", want: itemPtr("stripes")},
		{name: "explicit none is respected", color: "Navy", itemName: "Breton Striped Tee", pattern: "none", want: itemPtr("none")},
		{name: "empty pattern auto-fills from colour text", color: "navy tartan", itemName: "Plain Tee", want: itemPtr("check")},
		{name: "empty pattern auto-fills from name", color: "Navy", itemName: "Breton Striped Tee", want: itemPtr("stripes")},
		{name: "empty pattern with no match stays blank", color: "Navy", itemName: "Plain Tee"},
		{name: "invalid pattern", color: "Navy", itemName: "Plain Tee", pattern: "spotted", wantErr: service.ErrInvalidPattern},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			svc := service.NewItemService(service.NewItemServiceInput{Logger: slog.New(slog.DiscardHandler), Queries: store})
			if tt.wantErr == nil {
				store.EXPECT().CreateItem(mock.Anything, mock.MatchedBy(func(p db.CreateItemParams) bool {
					return assert.ObjectsAreEqual(tt.want, p.Pattern)
				})).Return(db.Item{ID: uuid.Must(uuid.NewV7())}, nil)
			}

			_, err := svc.CreateItem(t.Context(), userID, service.CreateItemInput{Name: tt.itemName, Category: "Tops", Color: tt.color, Pattern: tt.pattern})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitItemService_UpdateItemPattern(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		color   string
		pattern string
		want    *string
		wantErr error
	}{
		{name: "explicit pattern passes through", color: "Navy", pattern: "check", want: itemPtr("check")},
		{name: "explicit none is respected", color: "Navy", pattern: "none", want: itemPtr("none")},
		{name: "empty pattern auto-fills from colour text", color: "navy tartan", want: itemPtr("check")},
		{name: "invalid pattern", color: "Navy", pattern: "spotted", wantErr: service.ErrInvalidPattern},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			svc := service.NewItemService(service.NewItemServiceInput{Logger: slog.New(slog.DiscardHandler), Queries: store})
			if tt.wantErr == nil {
				store.EXPECT().UpdateItem(mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
					return assert.ObjectsAreEqual(tt.want, p.Pattern)
				})).Return(db.Item{ID: itemID}, nil)
			}

			_, err := svc.UpdateItem(t.Context(), itemID, service.UpdateItemInput{Name: "Tee", Category: "Tops", Color: tt.color, Pattern: tt.pattern})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
