package handlers

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
)

func formQuantity(form url.Values) *int {
	raw, ok := form["quantity"]
	if !ok {
		return nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw[0]))
	if err != nil {
		n = 0
	}
	return &n
}

func derefInt(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

func (h *ItemHandler) checkCopyCount(w http.ResponseWriter, r *http.Request, itemID uuid.UUID, req updateItemRequest) (*service.SetCopyCountInput, bool) {
	if req.Quantity == nil {
		return nil, true
	}
	ctx := r.Context()
	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return nil, false
		}
		h.logger.ErrorContext(ctx, "failed to get item for copy count", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		return nil, false
	}
	active, err := h.service.ActiveCopies(ctx, item)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list copies", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		return nil, false
	}
	want := *req.Quantity
	if want == len(active) {
		return nil, true
	}
	ids := parseIDs(req.ArchiveIDs)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	ids = slices.Compact(ids)
	if want < len(active) && len(ids) != len(active)-want {
		msg, _ := copyErrorMessage(service.ErrCopySelection)
		response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
		return nil, false
	}
	return &service.SetCopyCountInput{UserID: auth.MustGetFromContext(ctx).UserID, ItemID: itemID, Count: want, ArchiveIDs: ids}, true
}

func (h *ItemHandler) applyCopyCount(w http.ResponseWriter, r *http.Request, item service.Item, in service.SetCopyCountInput) (service.Item, bool) {
	ctx := r.Context()
	result, err := h.service.SetCopyCount(ctx, in)
	if err != nil {
		if msg, ok := copyErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return item, false
		}
		h.logger.ErrorContext(ctx, "failed to set copy count", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update copies")
		return item, false
	}
	if !slices.Contains(result.Archived, item.ID) {
		return item, true
	}
	active, err := h.service.ActiveCopies(ctx, item)
	if err != nil || len(active) == 0 {
		h.logger.WarnContext(ctx, "failed to find a remaining copy", slog.Any("error", err))
		return item, true
	}
	return active[0], true
}

func copyErrorMessage(err error) (string, bool) {
	switch {
	case errors.Is(err, service.ErrCopySelection):
		return "Pick which copies to archive", true
	case errors.Is(err, service.ErrTooManyCopies):
		return "You can own at most 12 of the same item", true
	case errors.Is(err, service.ErrItemNotFound):
		return "Item not found", true
	}
	return "", false
}
