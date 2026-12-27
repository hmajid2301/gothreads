package service

import (
	"errors"
	"fmt"

	"gothreads/internal/service/carelabel"
)

const MaxProductImageBytes = 10 << 20

var (
	ErrInvalidProductURL      = errors.New("invalid product url")
	ErrProductPageUnavailable = errors.New("product page unavailable")
	ErrProductPageBlocked     = errors.New("product page blocked automated access")
	ErrProductPageNotFound    = errors.New("product page not found")
	ErrProductPageTimeout     = errors.New("product page timed out")
	ErrProductImageTooLarge   = errors.New("product image too large")
)

type HTTPStatusError int

func (e HTTPStatusError) Error() string {
	return fmt.Sprintf("status %d", int(e))
}

type ProductDetails struct {
	Title            string
	Brand            string
	Price            *Money
	Description      string
	Category         string
	Color            string
	Materials        []Material
	WashingDetails   string
	CareInstructions []carelabel.Instruction
	ImageURLs        []string
	Formality        string
	Pattern          string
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
