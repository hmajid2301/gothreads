package service_test

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitCareHints(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		materials []service.Material
		want      []string
	}{
		{name: "none", want: nil},
		{name: "unknown material skipped", materials: []service.Material{{Name: "Bamboo"}}, want: nil},
		{
			name:      "case-insensitive, deduped across parts, in order",
			materials: []service.Material{{Name: "Suede", Part: "Outer"}, {Name: " LEATHER ", Part: "Lining"}, {Name: "suede", Part: "Trims"}},
			want:      []string{"Suede", " LEATHER "},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			hints := service.CareHints(tt.materials)
			var got []string
			for _, h := range hints {
				got = append(got, h.Material)
				assert.NotEmpty(t, h.Tips)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitCareHints_CoverCommonMaterials(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"Cotton", "Wool", "Cashmere", "Silk", "Linen", "Suede", "Leather", "Down", "Denim", "Viscose", "Elastane", "Polyester", "Gore-Tex"} {
		assert.Len(t, service.CareHints([]service.Material{{Name: name}}), 1, name)
	}
}

func TestUnitItemService_SuggestCare(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	shoe := service.Item{ID: itemID, Name: "Alnö", Category: "Shoes", Materials: []service.Material{{Name: "Suede", Part: "Outer"}, {Name: "Leather", Percent: pct(100), Part: "Lining"}}}
	wantCareItem := ai.CareItem{Name: "Alnö", Category: "Shoes", Materials: []string{"Outer: Suede", "Lining: 100% Leather"}}

	tests := []struct {
		name    string
		getErr  error
		tips    []string
		aiErr   error
		saveErr error
		want    string
		wantErr error
	}{
		{name: "saves joined tips", tips: []string{"Brush when dry", "Avoid rain"}, want: "Brush when dry\nAvoid rain"},
		{name: "missing item", getErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
		{name: "ai failure", aiErr: assert.AnError, wantErr: service.ErrCareUnavailable},
		{name: "ai returns nothing", tips: []string{}, wantErr: service.ErrCareUnavailable},
		{name: "item deleted before save", tips: []string{"x"}, saveErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, care := newCareTestService(t)
			store.EXPECT().GetItem(mock.Anything, itemID).Return(shoe, tt.getErr)
			if tt.getErr == nil {
				care.EXPECT().SuggestCare(mock.Anything, wantCareItem).Return(tt.tips, tt.aiErr)
			}
			if tt.aiErr == nil && len(tt.tips) > 0 {
				store.EXPECT().SetItemCareAI(mock.Anything, itemID, strings.Join(tt.tips, "\n")).Return(tt.saveErr)
			}

			got, err := svc.SuggestCare(t.Context(), itemID)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.CareAI)
		})
	}

	t.Run("no ai configured", func(t *testing.T) {
		t.Parallel()

		store := mocks.NewMockItemStore(t)
		store.EXPECT().GetItem(mock.Anything, itemID).Return(shoe, nil)
		svc := service.NewItemService(service.NewItemServiceInput{Logger: slog.New(slog.DiscardHandler), Store: store})

		_, err := svc.SuggestCare(t.Context(), itemID)
		require.ErrorIs(t, err, service.ErrCareUnavailable)
	})
}

func newCareTestService(t *testing.T) (*service.ItemService, *mocks.MockItemStore, *mocks.MockCareAdvisor) {
	t.Helper()

	store := mocks.NewMockItemStore(t)
	care := mocks.NewMockCareAdvisor(t)
	return service.NewItemService(service.NewItemServiceInput{
		Logger: slog.New(slog.DiscardHandler),
		Store:  store,
		AI:     service.ItemAI{Care: care},
	}), store, care
}
