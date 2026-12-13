package service

import "errors"

var (
	ErrInvalidProductURL      = errors.New("invalid product url")
	ErrProductPageUnavailable = errors.New("product page unavailable")
)

type ProductDetails struct {
	Title          string
	Brand          string
	Price          *Money
	Description    string
	Category       string
	Color          string
	Materials      []Material
	WashingDetails string
	ImageURLs      []string
}

func (d ProductDetails) Empty() bool {
	return d.Title == "" && d.Brand == "" && d.Price == nil
}

type ProductPage struct {
	Details ProductDetails
	Text    string
}

type ProductLinkPreview struct {
	Details ProductDetails
}

type CreateItemFromLinkInput struct {
	SourceURL      string
	ImageURL       string
	ImageData      []byte
	Name           string
	Description    string
	Category       string
	Brand          string
	Color          string
	Materials      []Material
	WashingDetails string
	Price          *Money
}
