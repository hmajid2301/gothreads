package handlers

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	PreviewPastedPage(ctx context.Context, sourceURL, rawHTML string) (service.ProductLinkPreview, error)
	Create(ctx context.Context, userID uuid.UUID, input service.CreateItemFromLinkInput) (service.Item, error)
	ListMaterialSuggestions(ctx context.Context) ([]string, error)
}

type ProductImportHandler struct {
	logger  *slog.Logger
	service ProductImportService
}

func NewProductImportHandler(logger *slog.Logger, service ProductImportService) *ProductImportHandler {
	return &ProductImportHandler{logger: logger, service: service}
}

func (h *ProductImportHandler) ShowFromLink(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.FromLink(materialSuggestions(r.Context(), h.logger, h.service))).ServeHTTP(w, r)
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

	pageHTML := r.FormValue("page_html")
	pasted := strings.TrimSpace(pageHTML) != ""
	var preview service.ProductLinkPreview
	var err error
	if pasted {
		preview, err = h.service.PreviewPastedPage(ctx, link, pageHTML)
	} else {
		preview, err = h.service.Preview(ctx, link)
	}

	switch {
	case errors.Is(err, service.ErrInvalidProductURL):
		templ.Handler(pages.FromLinkFailed(link, "That doesn't look like a web link")).ServeHTTP(w, r)
		return
	case err != nil && pasted:
		h.logger.WarnContext(ctx, "failed to read pasted product page", "url", link, "error", err)
		templ.Handler(pages.FromLinkFailed(link, "Couldn't read that page source")).ServeHTTP(w, r)
		return
	case err != nil:
		h.logger.WarnContext(ctx, "failed to read product page", "url", link, "error", err)
		templ.Handler(pages.FromLinkFailed(link, "Couldn't read that page")).ServeHTTP(w, r)
		return
	case previewEmpty(preview.Details) && pasted:
		templ.Handler(pages.FromLinkFailed(link, "No product details found in that page source")).ServeHTTP(w, r)
		return
	case previewEmpty(preview.Details):
		templ.Handler(pages.FromLinkFailed(link, "No product details found on that page")).ServeHTTP(w, r)
		return
	}

	templ.Handler(pages.FromLinkPreview(preview.Details, link)).ServeHTTP(w, r)
}

const maxImportLinks = 10

func (h *ProductImportHandler) Batch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	links := uniqueLinks(r.FormValue("urls"))
	switch {
	case len(links) == 0:
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Add a shop link first")
		return
	case len(links) > maxImportLinks:
		response.ErrorWithToast(w, r, http.StatusBadRequest, fmt.Sprintf("Add up to %d links at a time", maxImportLinks))
		return
	}

	cards := make([]templ.Component, 0, len(links))
	for _, link := range links {
		cards = append(cards, pages.FromLinkPending(link))
	}
	templ.Handler(templ.Join(cards...)).ServeHTTP(w, r)
}

func (h *ProductImportHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	imageData, ok := readOptionalImage(w, r)
	if !ok {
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

	materials, err := materialsFromForm(r)
	if err != nil {
		msg, _ := materialErrorMessage(err)
		response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
		return
	}

	item, err := h.service.Create(ctx, user.UserID, service.CreateItemFromLinkInput{
		SourceURL:      strings.TrimSpace(r.FormValue("source_url")),
		ImageURL:       strings.TrimSpace(r.FormValue("image_url")),
		ImageData:      imageData,
		Name:           strings.TrimSpace(r.FormValue("name")),
		Description:    strings.TrimSpace(r.FormValue("description")),
		Category:       category,
		Brand:          strings.TrimSpace(r.FormValue("brand")),
		Color:          strings.TrimSpace(r.FormValue("color")),
		Materials:      materials,
		WashingDetails: strings.TrimSpace(r.FormValue("washing_details")),
		Price:          price,
	})
	if err != nil {
		if errors.Is(err, service.ErrInvalidItem) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Give the item a name")
			return
		}
		if msg, ok := materialErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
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

func readOptionalImage(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseForm(); err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return nil, false
		}
		return nil, true
	}

	if err := parseMultipartForm(r); err != nil {
		response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "File larger than 15MB")
		return nil, false
	}
	file, _, err := r.FormFile("image")
	if errors.Is(err, http.ErrMissingFile) {
		return nil, true
	}
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo")
		return nil, false
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, maxImageSize+1))
	switch {
	case err != nil:
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo")
		return nil, false
	case len(data) == 0:
		return nil, true
	case len(data) > maxImageSize:
		response.ErrorWithToast(w, r, http.StatusRequestEntityTooLarge, "File larger than 15MB")
		return nil, false
	}
	if err := validateImageType(data); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Only JPEG, PNG, WEBP allowed")
		return nil, false
	}
	if err := validateImageDimensions(data); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Image too large")
		return nil, false
	}
	return data, true
}

func uniqueLinks(raw string) []string {
	seen := map[string]bool{}
	var links []string
	for _, link := range strings.Fields(raw) {
		if !seen[link] {
			seen[link] = true
			links = append(links, link)
		}
	}
	return links
}

func previewEmpty(d service.ProductDetails) bool {
	return d.Title == "" && d.Brand == "" && d.Price == nil &&
		d.Description == "" && d.Category == "" && d.Color == "" && len(d.Materials) == 0 &&
		len(d.ImageURLs) == 0
}

func validItemCategory(category string) bool {
	switch category {
	case "Tops", "Bottoms", "Shoes", "Outerwear", "Accessories", "Dresses":
		return true
	}
	return false
}
