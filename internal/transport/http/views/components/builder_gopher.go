package components

import (
	"fmt"
	"regexp"
	"strings"

	"gothreads/internal/service"
	"gothreads/internal/service/colours"
)

type gopherSlot int

const (
	gopherTop gopherSlot = iota
	gopherBottom
	gopherMid
	gopherOuter
	gopherShoes
	gopherHat
	gopherScarf
	gopherWatch
	gopherSlotCount
)

type gopherPiece struct {
	name, shape, colour, pattern string
}

type gopherWardrobe [gopherSlotCount]gopherPiece

func dressGopher(items []service.Item) gopherWardrobe {
	var worn gopherWardrobe
	for _, item := range items {
		slot, shape := gopherShape(item)
		if slot == gopherSlotCount {
			continue
		}
		swatch := ItemSwatch(item)
		if swatch == "" {
			swatch = colours.Match(item.Name)
		}
		colour := gopherSwatches[swatch]
		if colour == "" {
			colour = gopherSwatches[gopherDefaults[slot]]
		}
		pattern := item.Pattern
		if swatch == "Stripes" || strings.Contains(strings.ToLower(item.Name), "stripe") {
			pattern = "stripes"
		}
		worn[slot] = gopherPiece{name: item.Name, shape: shape, colour: colour, pattern: pattern}
	}
	return worn
}

func (w gopherWardrobe) empty() bool {
	return w == gopherWardrobe{}
}

func (w gopherWardrobe) label() string {
	var names []string
	for _, piece := range w {
		if piece.shape != "" {
			names = append(names, piece.name)
		}
	}
	switch len(names) {
	case 0:
		return "Gopher holding an empty hanger"
	case 1:
		return fmt.Sprintf("Gopher wearing %s", names[0])
	case 2:
		return fmt.Sprintf("Gopher wearing %s and %s", names[0], names[1])
	default:
		return fmt.Sprintf("Gopher wearing %s, and %s", strings.Join(names[:len(names)-1], ", "), names[len(names)-1])
	}
}

func gopherShape(item service.Item) (gopherSlot, string) {
	name := strings.ToLower(item.Name)
	switch item.Category {
	case "Tops", "Dresses":
		if gopherHood.MatchString(name) {
			return gopherMid, "hoodie"
		}
		return gopherTop, "tee"
	case "Bottoms":
		if gopherJogger.MatchString(name) {
			return gopherBottom, "joggers"
		}
		return gopherBottom, "trousers"
	case "Shoes":
		if gopherDressShoe.MatchString(name) {
			return gopherShoes, "derbies"
		}
		return gopherShoes, "trainers"
	case "Outerwear":
		return gopherOuterwear(name, item.OuterwearType)
	case "Accessories":
		switch {
		case item.AccessoryType == "Hat" || gopherHatName.MatchString(name):
			return gopherHat, "beanie"
		case item.AccessoryType == "Scarf" || strings.Contains(name, "scarf"):
			return gopherScarf, "scarf"
		case item.AccessoryType == "Watch" || strings.Contains(name, "watch"):
			return gopherWatch, "watch"
		}
	}
	return gopherSlotCount, ""
}

func gopherOuterwear(name, kind string) (gopherSlot, string) {
	switch kind {
	case "Jumper", "Sweatshirt", "Fleece":
		return gopherMid, "knit"
	case "Hoodie":
		return gopherMid, "hoodie"
	case "Cardigan":
		return gopherMid, "cardigan"
	case "Coat", "Raincoat", "Blazer", "Suit":
		return gopherOuter, "coat"
	case "Jacket", "Gilet":
		if strings.Contains(name, "bomber") {
			return gopherOuter, "bomber"
		}
		return gopherOuter, "jacket"
	}
	switch {
	case strings.Contains(name, "bomber"):
		return gopherOuter, "bomber"
	case strings.Contains(name, "cardigan"):
		return gopherMid, "cardigan"
	case gopherHood.MatchString(name):
		return gopherMid, "hoodie"
	case gopherKnit.MatchString(name):
		return gopherMid, "knit"
	case gopherCoat.MatchString(name):
		return gopherOuter, "coat"
	default:
		return gopherOuter, "jacket"
	}
}

var (
	gopherHood      = regexp.MustCompile(`\bhood(?:ie|y)\b`)
	gopherJogger    = regexp.MustCompile(`\b(?:joggers?|sweatpants?|track[ -]?pants?)\b`)
	gopherDressShoe = regexp.MustCompile(`\b(?:boots?|derb(?:y|ies)|brogues?|loafers?|oxfords?|monks?)\b`)
	gopherHatName   = regexp.MustCompile(`\b(?:hats?|caps?|beanies?)\b`)
	gopherKnit      = regexp.MustCompile(`\b(?:jumper|sweater|pullover|knit|sweatshirt|fleece)\b`)
	gopherCoat      = regexp.MustCompile(`\b(?:coat|overcoat|raincoat|parka|trench|mac|blazer|suit)\b`)
)

var gopherDefaults = [gopherSlotCount]string{"White", "Navy", "Grey", "Navy", "Grey", "Grey", "Burgundy", "Brown"}

var gopherSwatches = map[string]string{
	"Beige": "text-swatch-beige", "Black": "text-swatch-black", "Blue": "text-swatch-blue", "Brown": "text-swatch-brown",
	"Burgundy": "text-swatch-burgundy", "Green": "text-swatch-green", "Grey": "text-swatch-grey", "Light blue": "text-swatch-light-blue",
	"Navy": "text-swatch-navy", "Orange": "text-swatch-orange", "Pattern": "text-swatch-pattern", "Pink": "text-swatch-pink",
	"Purple": "text-swatch-purple", "Red": "text-swatch-red", "Stripes": "text-swatch-stripes", "White": "text-swatch-white", "Yellow": "text-swatch-yellow",
}
