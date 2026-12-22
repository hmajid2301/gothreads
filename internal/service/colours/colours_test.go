package colours_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service/colours"
)

func TestUnitMatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		text string
		want string
	}{
		{text: "", want: ""},
		{text: "Unknown", want: ""},
		{text: "Black", want: "Black"},
		{text: "  NAVY  ", want: "Navy"},
		{text: "Navy blue", want: "Navy"},
		{text: "Dark blue", want: "Navy"},
		{text: "Sky blue", want: "Light blue"},
		{text: "light-blue", want: "Light blue"},
		{text: "Blue", want: "Blue"},
		{text: "Indigo denim", want: "Blue"},
		{text: "Off white", want: "White"},
		{text: "Ecru", want: "Beige"},
		{text: "Stone", want: "Beige"},
		{text: "Camel", want: "Brown"},
		{text: "Charcoal", want: "Grey"},
		{text: "Heather gray", want: "Grey"},
		{text: "Olive", want: "Green"},
		{text: "Maroon", want: "Burgundy"},
		{text: "Rust", want: "Orange"},
		{text: "Mustard", want: "Yellow"},
		{text: "Lilac", want: "Purple"},
		{text: "Blush", want: "Pink"},
		{text: "Scarlet", want: "Red"},
		{text: "Blue/white", want: "Blue"},
		{text: "White and blue", want: "White"},
		{text: "Navy & white Breton stripe", want: "Stripes"},
		{text: "Striped", want: "Stripes"},
		{text: "Black watch tartan", want: "Pattern"},
		{text: "Floral print", want: "Pattern"},
		{text: "Multicolour", want: "Pattern"},
		{text: "Redwood", want: ""},
		{text: "Bluebell", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, colours.Match(tt.text))
		})
	}
}

func TestUnitValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want bool
	}{
		{name: "Light blue", want: true},
		{name: "Stripes", want: true},
		{name: "light blue", want: false},
		{name: "", want: false},
		{name: "Teal", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, colours.Valid(tt.name))
		})
	}
}

func TestUnitOrdered(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{name: "empty", in: nil, want: nil},
		{name: "sorts by swatch order", in: []string{"White", "Black", "Light blue", "Blue"}, want: []string{"Black", "Blue", "Light blue", "White"}},
		{name: "drops unknown and duplicates", in: []string{"Teal", "Navy", "Navy"}, want: []string{"Navy"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, colours.Ordered(tt.in))
		})
	}
}
