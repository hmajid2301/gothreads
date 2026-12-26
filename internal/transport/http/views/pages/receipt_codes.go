package pages

import (
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"rsc.io/qr"

	"gothreads/internal/code128"
	"gothreads/internal/transport/http/views/components"
)

const (
	barcodeQuiet = 10
	qrQuiet      = 4
)

type receiptBarcode struct {
	Text  string
	Bars  []code128.Bar
	Width int
}

type receiptQR struct {
	Path string
	Size int
}

func newReceiptBarcode(id uuid.UUID) (receiptBarcode, bool) {
	text := components.OutfitCode(id)
	code, err := code128.Encode(text)
	if err != nil {
		return receiptBarcode{}, false
	}
	bars := make([]code128.Bar, len(code.Bars))
	for i, bar := range code.Bars {
		bars[i] = code128.Bar{X: bar.X + barcodeQuiet, Width: bar.Width}
	}
	return receiptBarcode{Text: text, Bars: bars, Width: code.Modules + 2*barcodeQuiet}, true
}

// newReceiptQR draws each run of dark modules in a row as one path segment.
func newReceiptQR(url string) (receiptQR, bool) {
	if url == "" {
		return receiptQR{}, false
	}
	code, err := qr.Encode(url, qr.M)
	if err != nil {
		return receiptQR{}, false
	}
	var path strings.Builder
	for y := range code.Size {
		for x := 0; x < code.Size; {
			if !code.Black(x, y) {
				x++
				continue
			}
			start := x
			for x < code.Size && code.Black(x, y) {
				x++
			}
			fmt.Fprintf(&path, "M%d %dh%dv1h-%dz", start+qrQuiet, y+qrQuiet, x-start, x-start)
		}
	}
	return receiptQR{Path: path.String(), Size: code.Size + 2*qrQuiet}, true
}

func receiptShareURL(rows []ShareLinkView, now time.Time) string {
	var newest *ShareLinkView
	for i, row := range rows {
		if !row.Link.Expired(now) && (newest == nil || row.Link.CreatedAt.After(newest.Link.CreatedAt)) {
			newest = &rows[i]
		}
	}
	if newest == nil {
		return ""
	}
	return newest.URL
}
