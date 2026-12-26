package code128_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/code128"
)

func TestUnitSymbols(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want []int
	}{
		{name: "empty", text: "", want: []int{104, 1, 106}},
		{name: "single char", text: "A", want: []int{104, 33, 34, 106}},
		{name: "checksum weights by position", text: "AB", want: []int{104, 33, 34, 102, 106}},
		{name: "checksum wraps modulo 103", text: "~~", want: []int{104, 94, 94, 77, 106}},
		{name: "outfit id", text: "OUT-7F3A9C2E", want: []int{104, 47, 53, 52, 13, 23, 38, 19, 33, 25, 35, 18, 37, 53, 106}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := code128.Symbols(tt.text)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// Hex dumps from `zint -b 20 --dump -d <text>`; inputs avoid digit pairs, which zint packs into set C.
func TestUnitEncode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "single char", text: "A", want: "D2 14 62 2C 63 AC"},
		{name: "word", text: "Wikipedia", want: "D2 1D 1A 1A 61 28 69 4F 2C 84 26 86 92 C3 C9 63 AC"},
		{name: "outfit id", text: "OUT-7F3A9C2E", want: "D2 11 DB 77 6E 29 B9 DB A3 16 5C A3 1C B2 23 67 28 D1 BB B1 D6"},
		{name: "lower case and space", text: "a b~", want: "D2 12 C3 66 48 68 BD 9D 31 D6"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			code, err := code128.Encode(tt.text)

			require.NoError(t, err)
			assert.Equal(t, 11*(len(tt.text)+2)+13, code.Modules)
			assert.Equal(t, tt.want, hexDump(code))
		})
	}
}

func TestUnitEncodeRejectsUnsupportedChars(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
	}{
		{name: "control char", text: "OUT\n1"},
		{name: "non ascii", text: "OUT-é"},
		{name: "delete", text: "\x7f"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := code128.Encode(tt.text)

			require.ErrorIs(t, err, code128.ErrUnsupportedChar)
		})
	}
}

func hexDump(code code128.Barcode) string {
	bits := make([]byte, (code.Modules+7)/8*8)
	for _, bar := range code.Bars {
		for x := bar.X; x < bar.X+bar.Width; x++ {
			bits[x] = 1
		}
	}
	bytes := make([]string, len(bits)/8)
	for i := range bytes {
		var b byte
		for _, bit := range bits[i*8 : i*8+8] {
			b = b<<1 | bit
		}
		bytes[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(bytes, " ")
}
