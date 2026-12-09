package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type ProductScraper interface {
	Scrape(ctx context.Context, rawURL string) (service.ProductDetails, error)
}

// ProductPageHandler fills the item form from a retailer's product page.
type ProductPageHandler struct {
	logger  *slog.Logger
	scraper ProductScraper
}

func NewProductPageHandler(logger *slog.Logger, scraper ProductScraper) *ProductPageHandler {
	return &ProductPageHandler{logger: logger, scraper: scraper}
}

// FillFromLink reads the item form's Shop link, scrapes it, and swaps scraped
// values into the form fields that are still empty. Nothing is saved: the user
// reviews the draft and presses Update. A page that can't be read only warns,
// so the form stays as it was.
func (h *ProductPageHandler) FillFromLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	link := strings.TrimSpace(r.PostFormValue("source_url"))
	if link == "" {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Add a shop link first")
		return
	}

	details, err := h.scraper.Scrape(ctx, link)
	switch {
	case errors.Is(err, service.ErrInvalidProductURL):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "That doesn't look like a web link")
		return
	case err != nil:
		h.logger.WarnContext(ctx, "failed to read product page", slog.String("url", link), slog.Any("error", err))
		response.WarningWithToast(w, r, "Couldn't read that page. Fill the details in yourself.")
		return
	case details.Empty():
		response.WarningWithToast(w, r, "No product details found on that page.")
		return
	}

	fill := pages.ProductFill{}
	if strings.TrimSpace(r.PostFormValue("name")) == "" {
		fill.Name = details.Title
	}
	if strings.TrimSpace(r.PostFormValue("brand")) == "" {
		fill.Brand = details.Brand
	}
	if strings.TrimSpace(r.PostFormValue("price")) == "" && details.Price != nil && pages.SupportedCurrency(details.Price.Currency) {
		fill.Price = details.Price
	}

	filled := fill.Filled()
	if len(filled) == 0 {
		response.SuccessWithToast(w, r, "Nothing to fill: those fields already have values. Clear one to use the shop's.")
		return
	}

	templ.Handler(templ.Join(
		pages.ProductFillFields(fill),
		components.Toast(fmt.Sprintf("Filled %s from the link. Check, then Update.", joinFields(filled)), components.ToastSuccess),
	)).ServeHTTP(w, r)
}

// joinFields lists fields as "name", "name and brand" or "name, brand and price".
func joinFields(fields []string) string {
	if len(fields) == 1 {
		return fields[0]
	}
	return fmt.Sprintf("%s and %s", strings.Join(fields[:len(fields)-1], ", "), fields[len(fields)-1])
}
