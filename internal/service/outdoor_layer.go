package service

import "slices"

var OutdoorAccessoryTypes = []string{"Scarf", "Gloves", "Hat"}

func DefaultOutdoorLayer(item Item) bool {
	return item.Category == "Accessories" && slices.Contains(OutdoorAccessoryTypes, item.AccessoryType)
}

func IsOutdoorLayer(item Item) bool {
	if item.OutdoorLayer != nil {
		return *item.OutdoorLayer
	}
	return DefaultOutdoorLayer(item)
}
