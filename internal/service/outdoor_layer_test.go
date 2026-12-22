package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitDefaultOutdoorLayer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item service.Item
		want bool
	}{
		{name: "jacket", item: service.Item{Category: "Outerwear", OuterwearType: "Jacket"}, want: true},
		{name: "coat", item: service.Item{Category: "Outerwear", OuterwearType: "Coat"}, want: true},
		{name: "raincoat", item: service.Item{Category: "Outerwear", OuterwearType: "Raincoat"}, want: true},
		{name: "jumper", item: service.Item{Category: "Outerwear", OuterwearType: "Jumper"}, want: false},
		{name: "cardigan", item: service.Item{Category: "Outerwear", OuterwearType: "Cardigan"}, want: false},
		{name: "hoodie", item: service.Item{Category: "Outerwear", OuterwearType: "Hoodie"}, want: false},
		{name: "blazer", item: service.Item{Category: "Outerwear", OuterwearType: "Blazer"}, want: false},
		{name: "other", item: service.Item{Category: "Outerwear", OuterwearType: "Other"}, want: false},
		{name: "outerwear without type", item: service.Item{Category: "Outerwear"}, want: false},
		{name: "coat type outside outerwear", item: service.Item{Category: "Tops", OuterwearType: "Coat"}, want: false},
		{name: "scarf", item: service.Item{Category: "Accessories", AccessoryType: "Scarf"}, want: true},
		{name: "watch", item: service.Item{Category: "Accessories", AccessoryType: "Watch"}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.DefaultOutdoorLayer(tt.item))
		})
	}
}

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
		{name: "coat type override off", item: service.Item{Category: "Outerwear", OuterwearType: "Coat", OutdoorLayer: &no}, want: false},
		{name: "jumper type override on", item: service.Item{Category: "Outerwear", OuterwearType: "Jumper", OutdoorLayer: &yes}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.IsOutdoorLayer(tt.item))
		})
	}
}
