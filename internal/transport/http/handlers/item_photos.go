package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func (h *ItemHandler) AddPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	imageData, ok := readImageUpload(h.logger, w, r)
	if !ok {
		return
	}

	_, err = h.service.AddItemPhoto(ctx, service.AddItemPhotoInput{UserID: user.UserID, ItemID: itemID, ImageData: imageData})
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	case errors.Is(err, service.ErrItemPhotoLimit):
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "This item already has the maximum number of photos")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to add item photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to upload photo")
		return
	}

	h.renderItemGallery(ctx, w, r, itemID, "Photo added")
}

func (h *ItemHandler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, photoID, ok := itemPhotoIDs(w, r)
	if !ok {
		return
	}

	if err := h.service.DeleteItemPhoto(ctx, itemID, photoID); err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Photo not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete item photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete photo")
		return
	}

	h.renderItemGallery(ctx, w, r, itemID, "Photo removed")
}

func (h *ItemHandler) SetPhotoAsCover(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, photoID, ok := itemPhotoIDs(w, r)
	if !ok {
		return
	}

	if err := h.service.SetItemPhotoAsCover(ctx, itemID, photoID); err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Photo not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to set item cover photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to set cover photo")
		return
	}

	h.renderItemGallery(ctx, w, r, itemID, "Cover photo updated")
}

func (h *ItemHandler) renderItemGallery(ctx context.Context, w http.ResponseWriter, r *http.Request, itemID uuid.UUID, toast string) {
	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload item photos", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload item")
		return
	}
	templ.Handler(templ.Join(
		pages.ItemGallery(item, true),
		pages.CarePhotoOptionsUpdate(item),
		components.Toast(toast, components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func itemPhotoIDs(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return uuid.Nil, uuid.Nil, false
	}
	photoID, err := uuid.FromString(r.PathValue("photoID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo ID")
		return uuid.Nil, uuid.Nil, false
	}
	return itemID, photoID, true
}
