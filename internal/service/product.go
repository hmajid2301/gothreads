package service

import "errors"

var (
	ErrInvalidProductURL = errors.New("invalid product url")
	ErrProductPageUnavailable = errors.New("product page unavailable")
)

type ProductDetails struct {
	Title string
	Brand string
	Price *Money
}

func (d ProductDetails) Empty() bool {
	return d.Title == "" && d.Brand == "" && d.Price == nil
}
