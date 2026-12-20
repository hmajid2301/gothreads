package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitDefaultOutfitName(t *testing.T) {
	t.Parallel()

	tee := service.Item{Name: "White Tee", Category: "Tops"}
	coat := service.Item{Name: "Rain Coat", Category: "Outerwear"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms"}
	hat := service.Item{Name: "Beanie", Category: "Accessories"}
	scarf := service.Item{Name: "Scarf", Category: "Accessories"}
	yes := true
	parka := service.Item{Name: "Parka", Category: "Outerwear", OutdoorLayer: &yes}
	wool := service.Item{Name: "Wool Scarf", Category: "Accessories", AccessoryType: "Scarf"}

	tests := []struct {
		name  string
		items []service.Item
		want  string
	}{
		{name: "none", want: ""},
		{name: "one item", items: []service.Item{jeans}, want: "Jeans"},
		{name: "outerwear before tops", items: []service.Item{jeans, tee, coat}, want: "Rain Coat + White Tee"},
		{name: "accessories only keep their order", items: []service.Item{hat, scarf}, want: "Beanie + Scarf"},
		{name: "outdoor layers go after the outfit", items: []service.Item{parka, jeans, tee}, want: "White Tee + Jeans"},
		{name: "only outdoor layers still name", items: []service.Item{parka, wool}, want: "Parka + Wool Scarf"},
		{name: "unknown category goes last", items: []service.Item{{Name: "Thing", Category: "Other"}, hat}, want: "Beanie + Thing"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.DefaultOutfitName(tt.items))
		})
	}
}

func TestUnitOutfitService_NameOutfit(t *testing.T) {
	t.Parallel()

	coat := service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Rain Coat", Category: "Outerwear", Color: "Navy", Brand: "Rains",
		Description: "Waterproof mac.", Materials: []service.Material{{Name: "Polyester"}}, Seasons: []string{"autumn"},
	}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Category: "Tops", Color: "White"}
	ids := []uuid.UUID{coat.ID, tee.ID}
	summaries := []ai.OutfitNameItem{
		{
			Name: "Rain Coat", Category: "Outerwear", Color: "Navy", Brand: "Rains",
			Description: "Waterproof mac.", Materials: "Polyester", Seasons: []string{"autumn"},
		},
		{Name: "White Tee", Category: "Tops", Color: "White"},
	}

	tests := []struct {
		name    string
		items   []service.Item
		aiName  ai.OutfitName
		aiErr   error
		want    ai.OutfitName
		wantAI  bool
		wantErr error
	}{
		{
			name:   "ai names the outfit",
			items:  []service.Item{coat, tee},
			aiName: ai.OutfitName{Name: "Rainy Commute", Description: "Warm layers."},
			want:   ai.OutfitName{Name: "Rainy Commute", Description: "Warm layers."},
			wantAI: true,
		},
		{
			name:  "ai failure falls back to the item rule",
			items: []service.Item{coat, tee},
			aiErr: assert.AnError,
			want:  ai.OutfitName{Name: "Rain Coat + White Tee"},
		},
		{name: "no items found", wantErr: service.ErrNoItemsSelected},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, lister, _, _ := newTestOutfitService(t)
			namer := mocks.NewMockOutfitNamer(t)
			svc.WithNamer(namer)
			lister.EXPECT().ListItemsByID(mock.Anything, ids).Return(tt.items, nil)
			if len(tt.items) > 0 {
				namer.EXPECT().NameOutfit(mock.MatchedBy(func(ctx context.Context) bool {
					deadline, ok := ctx.Deadline()
					return ok && time.Until(deadline) <= 10*time.Second
				}), ai.NameOutfitInput{Items: summaries, Current: "Old Name"}).Return(tt.aiName, tt.aiErr)
			}

			got, byAI, err := svc.NameOutfit(t.Context(), service.NameOutfitInput{ItemIDs: ids, Current: "Old Name"})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantAI, byAI)
		})
	}
}
