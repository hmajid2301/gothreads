package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type ProductImportService interface {
	Preview(ctx context.Context, rawURL string) (service.ProductLinkPreview, error)
	Create(ctx context.Context, userID uuid.UUID, input service.CreateItemFromLinkInput) (service.Item, error)
}

type ProductImportHandler struct {
	logger  *slog.Logger
	service ProductImportService
}

func NewProductImportHandler(logger *slog.Logger, service ProductImportService) *ProductImportHandler {
	return &ProductImportHandler{logger: logger, service: service}
}

func (h *ProductImportHandler) ShowFromLink(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.FromLink()).ServeHTTP(w, r)
}

func (h *ProductImportHandler) Preview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	link := strings.TrimSpace(r.FormValue("url"))
	if link == "" {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Add a shop link first")
		return
	}

	preview, err := h.service.Preview(ctx, link)
	switch {
	case errors.Is(err, service.ErrInvalidProductURL):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "That doesn't look like a web link")
		return
	case err != nil:
		h.logger.WarnContext(ctx, "failed to read product page", "url", link, "error", err)
		response.WarningWithToast(w, r, "Couldn't read that page. Try another link.")
		return
	case previewEmpty(preview.Details):
		response.WarningWithToast(w, r, "No product details found on that page.")
		return
	}

	templ.Handler(pages.FromLinkPreview(preview.Details, link)).ServeHTTP(w, r)
}

func (h *ProductImportHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	category := r.FormValue("category")
	if !validItemCategory(category) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a category")
		return
	}

	price, err := parsePrice(r.FormValue("price"), r.FormValue("currency"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Price must be a positive amount like 79.99")
		return
	}

	item, err := h.service.Create(ctx, user.UserID, service.CreateItemFromLinkInput{
		SourceURL:   strings.TrimSpace(r.FormValue("source_url")),
		ImageURL:    strings.TrimSpace(r.FormValue("image_url")),
		Name:        strings.TrimSpace(r.FormValue("name")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Category:    category,
		Brand:       strings.TrimSpace(r.FormValue("brand")),
		Color:       strings.TrimSpace(r.FormValue("color")),
		Material:    strings.TrimSpace(r.FormValue("material")),
		Price:       price,
	})
	if err != nil {
		if errors.Is(err, service.ErrInvalidItem) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Give the item a name")
			return
		}
		h.logger.ErrorContext(ctx, "failed to create item from link", "error", err)
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Couldn't save that item. Try again later.")
		return
	}

	templ.Handler(templ.Join(
		pages.FromLinkDone(item),
		components.Toast("Added to your wardrobe", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func previewEmpty(d service.ProductDetails) bool {
	return d.Title == "" && d.Brand == "" && d.Price == nil &&
		d.Description == "" && d.Category == "" && d.Color == "" && d.Material == "" &&
		len(d.ImageURLs) == 0
}

func validItemCategory(category string) bool {
	switch category {
	case "Tops", "Bottoms", "Shoes", "Outerwear", "Accessories", "Dresses":
		return true
	}
	return false
}
