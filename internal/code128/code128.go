package code128

import (
	"errors"
	"fmt"
)

const (
	startB = 104
	stop   = 106
	modulo = 103
)

var ErrUnsupportedChar = errors.New("character not in Code 128 set B")

// patterns holds the bar/space module widths of each symbol value, starting with a bar.
var patterns = [107]string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312", "132212", "221213",
	"221312", "231212", "112232", "122132", "122231", "113222", "123122", "123221", "223211", "221132",
	"221231", "213212", "223112", "312131", "311222", "321122", "321221", "312212", "322112", "322211",
	"212123", "212321", "232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121", "313121", "211331",
	"231131", "213113", "213311", "213131", "311123", "311321", "331121", "312113", "312311", "332111",
	"314111", "221411", "431111", "111224", "111422", "121124", "121421", "141122", "141221", "112214",
	"112412", "122114", "122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112", "421211", "212141",
	"214121", "412121", "111143", "111341", "131141", "114113", "114311", "411113", "411311", "113141",
	"114131", "311141", "411131", "211412", "211214", "211232", "2331112",
}

type Bar struct {
	X     int
	Width int
}

type Barcode struct {
	Bars    []Bar
	Modules int
}

func Symbols(text string) ([]int, error) {
	symbols := make([]int, 0, len(text)+3)
	symbols = append(symbols, startB)
	sum := startB
	for i, r := range text {
		if r < ' ' || r > '~' {
			return nil, fmt.Errorf("failed to encode %q: %w", r, ErrUnsupportedChar)
		}
		v := int(r - ' ')
		symbols = append(symbols, v)
		sum += (i + 1) * v
	}
	return append(symbols, sum%modulo, stop), nil
}

func Encode(text string) (Barcode, error) {
	symbols, err := Symbols(text)
	if err != nil {
		return Barcode{}, err
	}
	var code Barcode
	for _, s := range symbols {
		for i, w := range patterns[s] {
			width := int(w - '0')
			if i%2 == 0 {
				code.Bars = append(code.Bars, Bar{X: code.Modules, Width: width})
			}
			code.Modules += width
		}
	}
	return code, nil
}
