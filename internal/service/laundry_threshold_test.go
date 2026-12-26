package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitEffectiveLaundryThreshold(t *testing.T) {
	t.Parallel()

	half := 50
	trim := 10
	most := 80

	tests := []struct {
		name string
		in   service.LaundryThresholdInput
		want int
	}{
		{
			name: "tops inherit the account default",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Tops"},
			want: 5,
		},
		{
			name: "shoes default to never wash",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Shoes"},
			want: service.NeverWashThreshold,
		},
		{
			name: "accessories default to never wash",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Accessories"},
			want: service.NeverWashThreshold,
		},
		{
			name: "a shoes category threshold set by the user is kept",
			in:   service.LaundryThresholdInput{Resolved: 10, Inherited: false, Category: "Shoes"},
			want: 10,
		},
		{
			name: "an item threshold on a cap is kept",
			in:   service.LaundryThresholdInput{Resolved: 3, Inherited: false, Category: "Accessories"},
			want: 3,
		},
		{
			name: "leather outerwear defaults to never wash",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Outerwear", Materials: []service.Material{{Name: "Lambskin leather"}}},
			want: service.NeverWashThreshold,
		},
		{
			name: "suede shell defaults to never wash",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Outerwear", Materials: []service.Material{{Name: "Suede", Part: "Shell", Percent: &half}}},
			want: service.NeverWashThreshold,
		},
		{
			name: "leather trim does not make a shirt never wash",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Tops", Materials: []service.Material{{Name: "Cotton"}, {Name: "Leather", Part: "Trims"}}},
			want: 5,
		},
		{
			name: "a small leather share does not count",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Bottoms", Materials: []service.Material{{Name: "Leather", Percent: &trim}}},
			want: 5,
		},
		{
			name: "cotton listed before leather without percentages stays washable",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Tops", Materials: []service.Material{{Name: "Cotton"}, {Name: "Leather"}}},
			want: 5,
		},
		{
			name: "leather listed first without percentages is the main material",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Outerwear", Materials: []service.Material{{Name: "Leather"}, {Name: "Cotton", Part: "Lining"}}},
			want: service.NeverWashThreshold,
		},
		{
			name: "upper-case leather and outer part match",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Outerwear", Materials: []service.Material{{Name: "LEATHER", Part: "OUTER", Percent: &most}}},
			want: service.NeverWashThreshold,
		},
		{
			name: "exactly half leather counts",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Bottoms", Materials: []service.Material{{Name: "Cotton", Percent: &half}, {Name: "Leather", Percent: &half}}},
			want: service.NeverWashThreshold,
		},
		{
			name: "a leather without a percentage beside measured materials does not count",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Tops", Materials: []service.Material{{Name: "Cotton", Percent: &most}, {Name: "Leather"}}},
			want: 5,
		},
		{
			name: "faux leather stays washable",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Outerwear", Materials: []service.Material{{Name: "Faux leather", Percent: &most}}},
			want: 5,
		},
		{
			name: "vegan suede stays washable",
			in:   service.LaundryThresholdInput{Resolved: 5, Inherited: true, Category: "Outerwear", Materials: []service.Material{{Name: "Vegan suede"}}},
			want: 5,
		},
		{
			name: "a leather jacket with an Outerwear threshold keeps it",
			in:   service.LaundryThresholdInput{Resolved: 8, Inherited: false, Category: "Outerwear", Materials: []service.Material{{Name: "Leather"}}},
			want: 8,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.EffectiveLaundryThreshold(tt.in))
		})
	}
}
