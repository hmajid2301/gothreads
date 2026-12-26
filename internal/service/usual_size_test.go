package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitUsualSize(t *testing.T) {
	uk := func(v string) service.Size { return service.Size{System: service.SizeUK, Value: v} }
	eu := func(v string) service.Size { return service.Size{System: service.SizeEU, Value: v} }
	letterM := service.Size{System: service.SizeLetter, Value: "M"}
	tailored := service.Size{System: service.SizeUKTailored, Value: "38R"}
	chest40 := service.Size{System: service.SizeChest, Value: "40"}

	tests := []struct {
		name   string
		mine   []service.MySize
		in     service.UsualSizeQuery
		want   service.Size
		wantOK bool
	}{
		{"brand match case-insensitive", []service.MySize{{Category: "Shoes", Brand: "Nike", Size: uk("9")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "nike"}, uk("9"), true},
		{"brand wins over general", []service.MySize{{Category: "Shoes", Size: uk("9")}, {Category: "Shoes", Brand: "Red Wing", Size: uk("8.5")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "Red Wing"}, uk("8.5"), true},
		{"brand match trimmed", []service.MySize{{Category: "Shoes", Brand: "Red Wing", Size: uk("8.5")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "  red wing "}, uk("8.5"), true},
		{"unknown brand falls back to single general", []service.MySize{{Category: "Shoes", Size: uk("9")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "Adidas"}, uk("9"), true},
		{"several general picks letter first", []service.MySize{{Category: "Outerwear", Size: tailored}, {Category: "Outerwear", Size: letterM}}, service.UsualSizeQuery{Category: "Outerwear"}, letterM, true},
		{"tops and shirts picks letter before chest", []service.MySize{{Category: "Tops", Size: chest40}, {Category: "Tops", Size: letterM}}, service.UsualSizeQuery{Category: "Tops", Brand: "Uniqlo"}, letterM, true},
		{"ambiguous brand", []service.MySize{{Category: "Shoes", Brand: "Nike", Size: uk("9")}, {Category: "Shoes", Brand: "Nike", Size: eu("43")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "Nike"}, service.Size{}, false},
		{"empty category", []service.MySize{{Category: "Shoes", Size: uk("9")}}, service.UsualSizeQuery{}, service.Size{}, false},
		{"no entries", nil, service.UsualSizeQuery{Category: "Shoes"}, service.Size{}, false},
		{"other category ignored", []service.MySize{{Category: "Tops", Size: letterM}}, service.UsualSizeQuery{Category: "Shoes"}, service.Size{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := service.UsualSize(tt.mine, tt.in)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitUsualSizesText(t *testing.T) {
	uk := func(v string) service.Size { return service.Size{System: service.SizeUK, Value: v} }
	letterM := service.Size{System: service.SizeLetter, Value: "M"}
	tailored := service.Size{System: service.SizeUKTailored, Value: "38R"}
	chest40 := service.Size{System: service.SizeChest, Value: "40"}

	tests := []struct {
		name string
		mine []service.MySize
		in   service.UsualSizeQuery
		want string
	}{
		{"brand only", []service.MySize{{Category: "Shoes", Brand: "Red Wing", Size: uk("8.5")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "Red Wing"}, "You're usually UK 8.5 in Red Wing"},
		{"several brand entries", []service.MySize{{Category: "Shoes", Brand: "Red Wing", Size: uk("9")}, {Category: "Shoes", Brand: "Red Wing", Size: uk("8.5")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "Red Wing"}, "You're usually UK 8.5 or UK 9 in Red Wing"},
		{"general only", []service.MySize{{Category: "Outerwear", Size: tailored}, {Category: "Outerwear", Size: letterM}}, service.UsualSizeQuery{Category: "Outerwear"}, "You're usually M in outerwear, UK 38R in jackets & suits"},
		{"tops and shirts", []service.MySize{{Category: "Tops", Size: chest40}, {Category: "Tops", Size: letterM}}, service.UsualSizeQuery{Category: "Tops"}, "You're usually M in tops, Chest 40 in shirts"},
		{"brand and general", []service.MySize{{Category: "Shoes", Size: uk("9")}, {Category: "Shoes", Brand: "Red Wing", Size: uk("8.5")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "Red Wing"}, "You're usually UK 8.5 in Red Wing, UK 9 in shoes"},
		{"brand case-insensitive uses stored spelling", []service.MySize{{Category: "Shoes", Brand: "Red Wing", Size: uk("8.5")}}, service.UsualSizeQuery{Category: "Shoes", Brand: "red wing"}, "You're usually UK 8.5 in Red Wing"},
		{"no match", []service.MySize{{Category: "Tops", Size: letterM}}, service.UsualSizeQuery{Category: "Shoes"}, ""},
		{"no category", []service.MySize{{Category: "Shoes", Size: uk("9")}}, service.UsualSizeQuery{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, service.UsualSizesText(tt.mine, tt.in))
		})
	}
}
