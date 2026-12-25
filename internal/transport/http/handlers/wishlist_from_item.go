package handlers

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

func (h *WishlistHandler) FromItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	items, err := h.items.ListItemsByID(ctx, []uuid.UUID{itemID})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get item for wishlist", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t add that to your wishlist. Try again.")
		return
	}
	if len(items) == 0 {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	}
	if _, err := h.wishlist.CreateWant(ctx, wantFromItem(items[0])); err != nil {
		h.logger.ErrorContext(ctx, "failed to add item to wishlist", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t add that to your wishlist. Try again.")
		return
	}
	response.SuccessWithToastAction(w, r, "Added to wishlist", components.ToastAction{Label: "Open", Href: "/wishlist"})
}

// A saved product needs a shop link, so items without one become a style want.
func wantFromItem(item service.Item) service.CreateWantInput {
	in := service.CreateWantInput{
		Kind:     service.WantStyle,
		Name:     item.Name,
		Notes:    fmt.Sprintf("Another one like my %s", item.Name),
		Brand:    item.Brand,
		Category: item.Category,
	}
	if item.Brand != "" {
		in.Name = fmt.Sprintf("%s %s", item.Brand, item.Name)
	}
	if item.SourceURL != "" {
		in.Kind, in.URL = service.WantProduct, item.SourceURL
	}
	return in
}
