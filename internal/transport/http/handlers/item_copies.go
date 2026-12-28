package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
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
	ids := service.UniqueIDs(parseIDs(req.ArchiveIDs))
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
		msg, ok := copyErrorMessage(err)
		if !ok {
			h.logger.ErrorContext(ctx, "failed to set copy count", slog.Any("error", err))
			msg = "Try again"
		}
		w.Header().Set("HX-Reswap", "none")
		response.WarningWithToast(w, r, fmt.Sprintf("Saved your changes, but couldn't change how many you own. %s", msg))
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

type archiveCopiesRequest struct {
	ArchiveIDs stringList `json:"archive_ids" validate:"required,min=1,max=11,dive,uuid"`
}

func (h *ItemHandler) Copies(w http.ResponseWriter, r *http.Request) {
	item, copies, ok := h.loadCopies(w, r)
	if !ok {
		return
	}
	templ.Handler(pages.ItemCopies(pages.ItemCopiesInput{Item: item, Copies: copies, Today: clock.Today(r.Context())})).ServeHTTP(w, r)
}

func (h *ItemHandler) AddCopy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	if _, err := h.service.AddItemCopies(ctx, service.AddItemCopiesInput{UserID: auth.MustGetFromContext(ctx).UserID, ItemID: itemID, Count: 1}); err != nil {
		if msg, ok := copyErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		h.logger.ErrorContext(ctx, "failed to add a copy", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to add a copy")
		return
	}
	item, copies, ok := h.loadCopies(w, r)
	if !ok {
		return
	}
	templ.Handler(templ.Join(
		pages.ItemCopiesOOB(pages.ItemCopiesInput{Item: item, Copies: copies, Today: clock.Today(ctx)}),
		components.Toast(fmt.Sprintf("Now ×%d", len(copies)), components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *ItemHandler) ArchiveCopy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	var req archiveCopiesRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick which copies to archive")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick which copies to archive")
		return
	}
	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to archive the copy")
		return
	}
	ids := parseIDs(req.ArchiveIDs)
	if err := h.service.ArchiveCopies(ctx, item, ids); err != nil {
		if msg, ok := copyErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		h.logger.ErrorContext(ctx, "failed to archive copies", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to archive the copy")
		return
	}
	copies, err := h.service.ActiveCopies(ctx, item)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list copies", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to list copies")
		return
	}
	msg := fmt.Sprintf("Archived · now ×%d", len(copies))
	if slices.Contains(ids, item.ID) && len(copies) > 0 {
		w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s", copies[0].ID))
		response.SuccessWithToast(w, r, msg)
		return
	}
	templ.Handler(templ.Join(pages.ItemCopiesOOB(pages.ItemCopiesInput{Item: item, Copies: copies, Today: clock.Today(ctx)}), components.Toast(msg, components.ToastSuccess))).ServeHTTP(w, r)
}

func (h *ItemHandler) loadCopies(w http.ResponseWriter, r *http.Request) (service.Item, []service.Item, bool) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return service.Item{}, nil, false
	}
	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return service.Item{}, nil, false
		}
		h.logger.ErrorContext(ctx, "failed to get item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
		return service.Item{}, nil, false
	}
	copies, err := h.service.ActiveCopies(ctx, item)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list copies", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to list copies")
		return service.Item{}, nil, false
	}
	return item, copies, true
}
