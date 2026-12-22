package service

import "slices"

var (
	OutdoorAccessoryTypes = []string{"Scarf", "Gloves", "Hat"}
	OutdoorOuterwearTypes = []string{"Jacket", "Coat", "Raincoat"}
)

func DefaultOutdoorLayer(item Item) bool {
	switch item.Category {
	case "Accessories":
		return slices.Contains(OutdoorAccessoryTypes, item.AccessoryType)
	case "Outerwear":
		return slices.Contains(OutdoorOuterwearTypes, item.OuterwearType)
	default:
		return false
	}
}

func IsOutdoorLayer(item Item) bool {
	if item.OutdoorLayer != nil {
		return *item.OutdoorLayer
	}
	return DefaultOutdoorLayer(item)
}
