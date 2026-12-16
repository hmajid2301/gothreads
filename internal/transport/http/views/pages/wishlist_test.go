package pages_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitWishlistCardUsualSizes(t *testing.T) {
	mine := []service.MySize{
		{Category: "Shoes", Brand: "Red Wing", Size: service.Size{System: service.SizeUK, Value: "8.5"}},
		{Category: "Shoes", Size: service.Size{System: service.SizeUK, Value: "9"}},
	}
	for _, tt := range []struct {
		name     string
		want     service.Want
		contains []string
		absent   []string
	}{
		{
			name: "brand and category",
			want: service.Want{
				Kind: service.WantProduct, Name: "Boots", Brand: "Red Wing", Category: "Shoes",
				Size: &service.Size{System: service.SizeUK, Value: "9"},
			},
			contains: []string{"You&#39;re usually UK 8.5 in Red Wing, UK 9 in shoes", "Planned: UK 9"},
		},
		{
			name:   "no category",
			want:   service.Want{Kind: service.WantStyle, Name: "Jacket"},
			absent: []string{"usually", "Planned"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			require.NoError(t, pages.WishlistCard(tt.want, "", mine).Render(t.Context(), &buf))
			for _, s := range tt.contains {
				require.Contains(t, buf.String(), s)
			}
			for _, s := range tt.absent {
				require.NotContains(t, buf.String(), s)
			}
		})
	}
}
