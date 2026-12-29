package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitCorePieces(t *testing.T) {
	t.Parallel()

	yes := true
	no := false
	coat := service.Item{Name: "Coat", Category: "Outerwear", OuterwearType: "Coat"}
	blazer := service.Item{Name: "Blazer", Category: "Outerwear", OuterwearType: "Blazer"}
	jumper := service.Item{Name: "Jumper", Category: "Outerwear", OuterwearType: "Jumper"}
	cardigan := service.Item{Name: "Cardigan", Category: "Outerwear", OuterwearType: "Cardigan"}
	flagged := service.Item{Name: "Gilet", Category: "Outerwear", OuterwearType: "Gilet", OutdoorLayer: &yes}
	unflagged := service.Item{Name: "Indoor jacket", Category: "Outerwear", OuterwearType: "Jacket", OutdoorLayer: &no}
	tee := service.Item{Name: "Tee", Category: "Tops"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms"}
	boots := service.Item{Name: "Boots", Category: "Shoes"}
	watch := service.Item{Name: "Watch", Category: "Accessories"}

	tests := []struct {
		name  string
		items []service.Item
		want  [4]string
	}{
		{
			name:  "fixed slots ignore accessories",
			items: []service.Item{boots, watch, jeans, tee, coat},
			want:  [4]string{"Coat", "Tee", "Jeans", "Boots"},
		},
		{
			name:  "coat beats a mid-layer listed after it",
			items: []service.Item{tee, coat, jumper, jeans},
			want:  [4]string{"Coat", "Tee", "Jeans", ""},
		},
		{
			name:  "blazer beats a cardigan",
			items: []service.Item{cardigan, blazer, tee},
			want:  [4]string{"Blazer", "Tee", "", ""},
		},
		{
			name:  "outdoor flag wins over the type",
			items: []service.Item{unflagged, flagged, tee},
			want:  [4]string{"Gilet", "Tee", "", ""},
		},
		{
			name:  "without a top the mid-layer fills the top slot",
			items: []service.Item{coat, jumper, jeans},
			want:  [4]string{"Coat", "Jumper", "Jeans", ""},
		},
		{
			name:  "a lone outer piece is the top",
			items: []service.Item{jumper, jeans},
			want:  [4]string{"", "Jumper", "Jeans", ""},
		},
		{
			name:  "a lone coat stays the outer layer",
			items: []service.Item{coat, jeans, boots},
			want:  [4]string{"Coat", "", "Jeans", "Boots"},
		},
		{
			name: "empty outfit",
			want: [4]string{"", "", "", ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.CorePieces(tt.items)

			var names [4]string
			for i, item := range got {
				if item != nil {
					names[i] = item.Name
				}
			}
			assert.Equal(t, tt.want, names)
		})
	}
}

func TestUnitExtraPieces(t *testing.T) {
	t.Parallel()

	coat := service.Item{Name: "Coat", Category: "Outerwear", OuterwearType: "Coat"}
	jumper := service.Item{Name: "Jumper", Category: "Outerwear", OuterwearType: "Jumper"}
	tee := service.Item{Name: "Tee", Category: "Tops"}
	shirt := service.Item{Name: "Shirt", Category: "Tops"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms"}
	boots := service.Item{Name: "Boots", Category: "Shoes"}
	watch := service.Item{Name: "Watch", Category: "Accessories"}
	cap := service.Item{Name: "Cap", Category: "Accessories"}

	tests := []struct {
		name  string
		items []service.Item
		want  []string
	}{
		{name: "no items", items: nil, want: nil},
		{name: "a full core leaves nothing over", items: []service.Item{coat, tee, jeans, boots}, want: nil},
		{name: "accessories keep their order", items: []service.Item{cap, tee, watch, jeans}, want: []string{"Cap", "Watch"}},
		{name: "a second top and a mid-layer under the coat", items: []service.Item{tee, coat, shirt, jumper, jeans}, want: []string{"Shirt", "Jumper"}},
		{name: "duplicates of a core piece still count once", items: []service.Item{tee, tee}, want: []string{"Tee"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, item := range service.ExtraPieces(tt.items) {
				got = append(got, item.Name)
			}

			assert.Equal(t, tt.want, got)
		})
	}
}
