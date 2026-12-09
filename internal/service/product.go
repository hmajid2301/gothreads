package service

import "errors"

var (
	// ErrInvalidProductURL means the link isn't an http(s) URL we can fetch.
	ErrInvalidProductURL = errors.New("invalid product url")
	// ErrProductPageUnavailable means the page couldn't be fetched or read.
	ErrProductPageUnavailable = errors.New("product page unavailable")
)

// ProductDetails is what a retailer's product page says about an item. Any
// field can be empty: extraction is best-effort.
type ProductDetails struct {
	Title string
	Brand string
	Price *Money
}

// Empty reports whether nothing was found.
func (d ProductDetails) Empty() bool {
	return d.Title == "" && d.Brand == "" && d.Price == nil
}
