package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitIsOutdoorLayer(t *testing.T) {
	t.Parallel()

	yes, no := true, false
	tests := []struct {
		name string
		item service.Item
		want bool
	}{
		{name: "scarf defaults outdoor", item: service.Item{Category: "Accessories", AccessoryType: "Scarf"}, want: true},
		{name: "gloves default outdoor", item: service.Item{Category: "Accessories", AccessoryType: "Gloves"}, want: true},
		{name: "hat defaults outdoor", item: service.Item{Category: "Accessories", AccessoryType: "Hat"}, want: true},
		{name: "watch defaults indoor", item: service.Item{Category: "Accessories", AccessoryType: "Watch"}, want: false},
		{name: "outerwear defaults indoor", item: service.Item{Category: "Outerwear"}, want: false},
		{name: "tops default indoor", item: service.Item{Category: "Tops"}, want: false},
		{name: "coat override", item: service.Item{Category: "Outerwear", OutdoorLayer: &yes}, want: true},
		{name: "scarf override off", item: service.Item{Category: "Accessories", AccessoryType: "Scarf", OutdoorLayer: &no}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.IsOutdoorLayer(tt.item))
		})
	}
}
